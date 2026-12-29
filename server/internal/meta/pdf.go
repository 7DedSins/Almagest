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
	file     *bookfile.File
	limits   bookfile.Limits
	base     int64      // The place of the mark "%PDF-". Some files have rubbish in front, and all places count from the mark.
	tables   []pdfTable // The newest first. A program that changes a PDF only adds pieces and a table at its end.
	sections int        // In all tables together.
	steps    int        // Pieces that were looked up.
	err      error      // The first error while reading. The file remembers it too, and every later read fails at once.
}

// pdfTable is one table. Its lines stay in the file, because a large book has 100,000 of them and only a few are needed.
type pdfTable struct {
	trailer  pdfDict // The dictionary behind the table. Its Root is the piece where everything begins.
	sections []pdfSection
}

// pdfSection says that the lines for count pieces, beginning with the number first, are at the byte place. Each line has width bytes.
type pdfSection struct {
	first, count, place, width int64
}

// PDF reads the number of pages. A PDF that it does not understand gives 0 and no error: other programs repair such files, so nobody should call them
// damaged here. Only an error of the storage is returned.
func PDF(file *bookfile.File) (Info, error) {
	r := pdfReader{file: file, limits: file.Limits()}
	r.findTables()
	pages := r.pages()
	var bookErr *bookfile.BookError

	switch {
	case r.err == nil:
		return Info{Pages: pages}, nil
	case errors.As(r.err, &bookErr):
		// Too much would have to be read. That is no reason to call the book bad either.
		return Info{}, nil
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

	// Not every program counts from the mark. The word "xref" shows which way is right.
	if r.parserAt(place, 64).word() != "xref" {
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

// tableAt reads one table: the word xref, sections, the word trailer and a dictionary. It jumps over the lines:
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
		return table, false
	}

	for ; r.sections < r.limits.Tokens; r.sections++ {
		// 256 bytes are plenty for two numbers and the spaces around them.
		p = r.parserAt(p.place(), 256)
		word := p.word()

		if word == "trailer" {
			value, _ := r.parserAt(p.place(), r.limits.Piece).value()
			trailer, ok := value.(pdfDict)
			table.trailer = trailer
			return table, ok
		}

		first, err := strconv.ParseInt(word, 10, 64)
		count, ok := p.integer()
		p.skip()

		if err != nil || !ok || first < 0 || count < 0 {
			return table, false
		}

		if count > 0 {
			section := r.sectionAt(p.place(), first, count)
			table.sections = append(table.sections, section)
			p = r.parserAt(section.place+section.count*section.width, 1)
		}
	}

	return table, false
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

// piece gives the value of a piece. The newest table that has a line for it decides, also when the line says that the piece was taken away.
func (r *pdfReader) piece(number int64) (any, bool) {
	r.steps++

	// A piece can say "look at piece 5", and piece 5 can say the same about the first one.
	if r.steps > r.limits.Steps {
		return nil, false
	}

	for _, table := range r.tables {
		for _, section := range table.sections {
			if number < section.first || number-section.first >= section.count {
				continue
			}

			line := r.parserAt(section.place+(number-section.first)*section.width, 18).data

			// n means "in use", and f means "free".
			if len(line) < 18 || line[17] != 'n' {
				return nil, false
			}

			place, err := strconv.ParseInt(string(line[:10]), 10, 64)

			if err != nil {
				return nil, false
			}

			return r.pieceAt(place, number)
		}
	}

	return nil, false
}

// pieceAt reads "12 0 obj" and the value behind it. Another number at this place means that the table is wrong.
func (r *pdfReader) pieceAt(place, number int64) (any, bool) {
	// Most pieces are small. Only when the value does not end in the first 4 KB, more is read.
	for _, size := range []int{4096, r.limits.Piece} {
		p := r.parserAt(place, size)
		found, ok := p.integer()

		if !ok || found != number {
			return nil, false
		}

		p.word() // The generation. It is almost always 0, and nobody needs it.
		p.word() // "obj"

		// When nothing is left behind the value, it may have been cut off: "12" can be the start of "123".
		if value, ok := p.value(); ok && len(p.data) > 0 {
			return value, true
		}
	}

	return nil, false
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

// pages follows Root to Pages to Count. A type assertion that fails gives an empty dictionary, and an empty dictionary gives nil for every name.
func (r *pdfReader) pages() int {
	for _, table := range r.tables {
		if table.trailer["Root"] == nil {
			continue
		}

		root, _ := r.resolve(table.trailer["Root"]).(pdfDict)
		tree, _ := r.resolve(root["Pages"]).(pdfDict)
		count, _ := r.resolve(tree["Count"]).(int64)

		if count >= 1 && count <= maxPDFPages {
			return int(count)
		}

		return 0
	}

	return 0
}
