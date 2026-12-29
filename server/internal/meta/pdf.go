package meta

import (
	"bytes"
	"errors"
	"strconv"

	"github.com/7DedSins/Almagest/server/internal/bookfile"
)

// maxPDFPages is more than any real book has. A larger number is a mistake or a trick.
const maxPDFPages = 100_000

// pdfReader finds the pieces of a PDF. Each piece has a number, and tables near the end of the file say at which byte it begins.
type pdfReader struct {
	file       *bookfile.File
	limits     bookfile.Limits
	base       int64      // The place of the mark "%PDF-". Some files have rubbish in front, and all places count from the mark.
	tables     []pdfTable // The newest first. A program that changes a PDF only adds pieces and a table at its end.
	sections   int        // In all tables together.
	tableBytes int64      // Bytes unpacked from compressed tables so far.
	lastPack   *pdfPack   // Several pieces in a row often come from the same pack.
	steps      int        // Pieces that were looked up.
	err        error      // The first error while reading. The file remembers it too, and every later read fails at once.
}

// pdfTable is one table. Its lines stay in the file unless they had to be unpacked, because a large book has 100,000 of them and only a few are needed.
type pdfTable struct {
	trailer  pdfDict // The dictionary behind an old table or at the start of a compressed one. Its Root is the piece where everything begins.
	sections []pdfSection
}

// pdfSection holds the lines for count pieces, beginning with the number first. Each line has width bytes.
type pdfSection struct {
	first, count, place, width int64
	lines                      []byte // Unpacked lines, or nil when they are still in the file at place.
	widths                     [3]int // Bytes in each of the three numbers of an unpacked line.
}

// PDF reads the page count, title, sort title, language and authors. Fields that it cannot read are empty or zero. Other programs repair such files,
// so nobody should call them damaged here. Only an error of the storage is returned.
func PDF(file *bookfile.File) (Info, error) {
	r := pdfReader{file: file, limits: file.Limits()}
	r.findTables()
	root := r.catalog()
	pages := r.pages(root)
	var info Info

	if r.err == nil {
		info.Pages = pages
		r.readText(root, &info)
	}

	var bookErr *bookfile.BookError

	switch {
	case r.err == nil:
		return info, nil
	case errors.As(r.err, &bookErr):
		// Too much would have to be read. That is no reason to call the book bad either.
		return info, nil
	}

	return Info{}, r.err
}

// parserAt gives a parser for up to size bytes that begin at a place, counted from the mark. A place outside the file gives an empty one.
func (r *pdfReader) parserAt(place int64, size int) *pdfParser {
	// Subtracting cannot go wrong as adding could: a hostile place can be almost as large as an int64.
	left := r.file.Size() - r.base - place

	if place < 0 || left <= 0 {
		return &pdfParser{}
	}

	data := make([]byte, min(int64(size), left))

	if _, err := r.file.ReadAt(data, r.base+place); err != nil {
		if r.err == nil {
			r.err = err
		}

		return &pdfParser{}
	}

	return &pdfParser{data: data, end: place + int64(len(data)), nesting: r.limits.Nesting}
}

// findTables finds the newest table and then each one before it. The end of the file looks like this, with the place of the newest table:
//
//	startxref
//	116
//	%%EOF
func (r *pdfReader) findTables() {
	base := bytes.Index(r.parserAt(0, 1024).data, []byte("%PDF-"))
	tail := r.parserAt(max(0, r.file.Size()-2048), 2048)
	mark := bytes.LastIndex(tail.data, []byte("startxref"))

	if base < 0 || mark < 0 {
		return
	}

	tail.data = tail.data[mark+len("startxref"):]
	place, ok := tail.integer()

	if !ok {
		return
	}

	r.base = int64(base)

	// Not every program counts from the mark. The word "xref" or the header of a piece shows which way is right.
	if r.base != 0 && !r.parserAt(place, 64).tableStart() {
		r.base = 0
	}

	// A hostile file can lead from table to table in a circle. After 50 tables it is over.
	for ok && len(r.tables) < r.limits.Tables {
		var table pdfTable
		table, ok = r.tableAt(place)

		if ok {
			r.tables = append(r.tables, table)
			place, ok = table.trailer["Prev"].(int64)
		}
	}
}

// tableStart tells whether a table begins here: an old one with the word xref, or a compressed one, which is a piece such as "6 0 obj". p is a copy of the
// parser and not a pointer to it, and next is another copy. So the second try begins at the same place as the first.
func (p pdfParser) tableStart() bool {
	if next := p; next.word() == "xref" {
		return true
	}

	_, ok := p.pieceHeader()
	return ok
}

// tableAt reads one compressed or old table. An old table has the word xref, sections, the word trailer and a dictionary. It jumps over the lines:
//
//	xref
//	0 3
//	0000000000 65535 f
//	0000000016 00000 n
//	0000000075 00000 n
//	trailer
//	<< /Size 3 /Root 1 0 R >>
func (r *pdfReader) tableAt(place int64) (pdfTable, bool) {
	var table pdfTable
	p := r.parserAt(place, 64)

	if p.word() != "xref" {
		return r.streamTable(place)
	}

	for {
		// 256 bytes are plenty for two numbers and the spaces around them.
		p = r.parserAt(p.place(), 256)
		word := p.word()

		if word == "trailer" {
			value, _ := r.parserAt(p.place(), r.limits.Piece).value()
			trailer, ok := value.(pdfDict)
			table.trailer = trailer

			// A file for old and new programs has a second, compressed table. The old one calls the packed pieces free, so the new one is asked first.
			if extra, ok := trailer["XRefStm"].(int64); ok {
				if compressed, ok := r.streamTable(extra); ok {
					table.sections = append(compressed.sections, table.sections...)
				}
			}

			return table, ok
		}

		first, err := strconv.ParseInt(word, 10, 64)
		count, ok := p.integer()
		p.skip()

		if err != nil || !ok || first < 0 || count < 0 || r.sections >= r.limits.Tokens {
			return table, false
		}

		r.sections++

		if count > 0 {
			section := r.sectionAt(p.place(), first, count)
			table.sections = append(table.sections, section)
			p = r.parserAt(section.place+section.count*section.width, 1)
		}
	}
}

// sectionAt looks only at the first line of a section, at the byte place.
func (r *pdfReader) sectionAt(place, first, count int64) pdfSection {
	section := pdfSection{first: first, count: count, place: place, width: 20}
	line := r.parserAt(place, 20).data

	// "0000000016 00000 n" has 18 bytes, and the end of the line should have 2. With only 1, byte 20 belongs to the next line already.
	if len(line) == 20 && !pdfSpace(line[19]) {
		section.width = 19
	}

	// Some programs write "1 6" above a list that begins with piece 0. Its line is always this one.
	if first == 1 && bytes.HasPrefix(line, []byte("0000000000 65535 f")) {
		section.first = 0
	}

	return section
}

// piece gives the value of a piece, whether it stands on its own or belongs to a pack.
func (r *pdfReader) piece(number int64) (any, bool) {
	place, packed, ok := r.piecePlace(number)

	if !ok {
		return nil, false
	}

	if packed {
		return r.packed(place, number)
	}

	value, _, ok := r.pieceAt(place, number)
	return value, ok
}

// piecePlace looks up the byte place or pack number. The newest table with a line for the piece decides, even when it says the piece was taken away.
func (r *pdfReader) piecePlace(number int64) (int64, bool, bool) {
	r.steps++

	// A piece can say "look at piece 5", and piece 5 can say the same about the first one.
	if number < 0 || r.steps > r.limits.Steps {
		return 0, false, false
	}

	for _, table := range r.tables {
		for _, section := range table.sections {
			index := number - section.first

			if index < 0 || index >= section.count {
				continue
			}

			if section.lines != nil {
				return section.streamPlace(index)
			}

			line := r.parserAt(section.place+index*section.width, 18).data

			// n means "in use", and f means "free".
			if len(line) < 18 || line[17] != 'n' {
				return 0, false, false
			}

			place, err := strconv.ParseInt(string(line[:10]), 10, 64)
			return place, false, err == nil
		}
	}

	return 0, false, false
}

// streamPlace reads one line of a compressed table. With the widths 1, 4 and 2, the bytes 02 00000005 0001 say: kind 2, pack 5, place 1 in the pack. Kind 1
// means that the piece stands on its own, and then the second number is its place in the file. The third number is not needed: a pack is searched by number.
func (s pdfSection) streamPlace(index int64) (int64, bool, bool) {
	line := s.lines[index*s.width:]
	kind := uint64(1)

	if s.widths[0] > 0 {
		kind = pdfDigits(line[:s.widths[0]])
	}

	place := pdfDigits(line[s.widths[0] : s.widths[0]+s.widths[1]])

	// A number too large for int64 becomes negative here, and no piece is at a negative place.
	return int64(place), kind == 2, kind == 1 || kind == 2
}

// pdfDigits makes one number from bytes, the largest digit first: 01 2C is 1*256 + 44 = 300.
func pdfDigits(data []byte) uint64 {
	var number uint64

	for _, digit := range data {
		number = number<<8 | uint64(digit)
	}

	return number
}

// pieceHeader reads "12 0 obj". The generation is almost always 0, and nobody needs it after the header.
func (p *pdfParser) pieceHeader() (int64, bool) {
	number, ok := p.integer()
	generation, generationOK := p.integer()
	return number, ok && number >= 0 && generationOK && generation >= 0 && p.word() == "obj"
}

// pieceAt reads "12 0 obj" and the value behind it, and gives the place behind the value too. Another number at this place means that the table is wrong.
// With the number -1, every piece is right.
func (r *pdfReader) pieceAt(place, number int64) (value any, end int64, ok bool) {
	// Most pieces are small. Only when the value does not end in the first 4 KB, more is read.
	for _, size := range []int{4096, r.limits.Piece} {
		p := r.parserAt(place, size)
		found, ok := p.pieceHeader()

		if !ok || number >= 0 && found != number {
			return nil, 0, false
		}

		// When nothing is left behind the value, it may have been cut off: "12" can be the start of "123".
		if value, ok := p.value(); ok && len(p.data) > 0 {
			return value, p.place(), true
		}
	}

	return nil, 0, false
}

// resolve gives the value itself when there is only a reference such as "5 0 R", which means "look at piece 5".
func (r *pdfReader) resolve(value any) any {
	for {
		ref, ok := value.(pdfRef)

		if !ok {
			return value
		}

		// A piece that is not there counts as null, and that is no reference, so the loop ends.
		value, _ = r.piece(ref.number)
	}
}

// catalog gives the dictionary behind the newest Root. A missing or unreadable Root gives an empty dictionary.
func (r *pdfReader) catalog() pdfDict {
	for _, table := range r.tables {
		if table.trailer["Root"] == nil {
			continue
		}

		root, _ := r.resolve(table.trailer["Root"]).(pdfDict)
		return root
	}

	return nil
}

// pages follows Pages to Count in the catalog. A failed type assertion gives zero, and a count outside the allowed range also gives zero.
func (r *pdfReader) pages(root pdfDict) int {
	tree, _ := r.resolve(root["Pages"]).(pdfDict)
	count, _ := r.resolve(tree["Count"]).(int64)

	if count >= 1 && count <= maxPDFPages {
		return int(count)
	}

	return 0
}
