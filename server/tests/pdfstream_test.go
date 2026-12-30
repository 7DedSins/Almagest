package tests

import (
	"bytes"
	"compress/zlib"
	"fmt"
	"math/rand"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/7DedSins/Almagest/server/internal/bookfile"
	"github.com/7DedSins/Almagest/server/internal/meta"
)

// zipped packs data as most PDF programs do it.
func zipped(data string) string {
	var out bytes.Buffer
	w := zlib.NewWriter(&out)

	// Writing into memory cannot fail.
	if _, err := w.Write([]byte(data)); err != nil {
		panic(err)
	}

	if err := w.Close(); err != nil {
		panic(err)
	}

	return out.String()
}

// packedPiece writes a piece with a stream. more goes into its dictionary.
func (p *pdfBuilder) packedPiece(number int, more, content string) *pdfBuilder {
	return p.piece(number, fmt.Sprintf("<< %s /Length %d >>\nstream\n%s\nendstream", more, len(content), content))
}

// line writes one line of a compressed table: 1 byte for the kind, 4 for the first number and 2 for the second.
func line(kind, a, b int) string {
	return string([]byte{byte(kind), byte(a >> 24), byte(a >> 16), byte(a >> 8), byte(a), byte(b >> 8), byte(b)})
}

// pngUp is the prediction that nearly all programs use for tables: each byte says how much more it is than the one above.
func pngUp(data string, columns int) string {
	var out strings.Builder
	above := make([]byte, columns)

	for start := 0; start < len(data); start += columns {
		out.WriteByte(2)

		for i := range columns {
			b := data[start+i]
			out.WriteByte(b - above[i])
			above[i] = b
		}
	}

	return out.String()
}

// modernPDF has its catalog and page tree in pack 5, and a compressed table as piece 6. change may damage the parts before they are written.
type modernPDF struct {
	pack, packMore   string
	table, tableMore string // table is nil when empty: then it is made from the places.
	filter           func(string) string
}

func (m modernPDF) String() string {
	pack := m.pack

	if pack == "" {
		first, second := "<< /Type /Catalog /Pages 2 0 R >>", "<< /Type /Pages /Count 8 >>"
		header := fmt.Sprintf("1 0 2 %d ", len(first)+1)
		pack = header + first + " " + second
		m.packMore = fmt.Sprintf("/N 2 /First %d ", len(header)) + m.packMore
	}

	filter := m.filter

	if filter == nil {
		filter = zipped
		m.packMore += " /Filter /FlateDecode"
	}

	p := newPDF().packedPiece(5, "/Type /ObjStm "+m.packMore, filter(pack))
	place := p.text.Len()
	table := m.table

	if table == "" {
		table = line(0, 0, 65535) + line(2, 5, 0) + line(2, 5, 1) + line(0, 0, 0) + line(0, 0, 0) + line(1, p.places[5], 0) + line(1, place, 0)
	}

	more := m.tableMore

	if more == "" {
		more = "/Size 7 /W [1 4 2] /Filter /FlateDecode /DecodeParms << /Predictor 12 /Columns 7 >>"
		table = zipped(pngUp(table, 7))
	}

	p.packedPiece(6, "/Type /XRef /Root 1 0 R "+more, table)
	fmt.Fprintf(&p.text, "startxref\n%d\n%%%%EOF\n", place)

	return p.String()
}

func TestPDFCompressed(t *testing.T) {
	wantPages(t, "ordinary", modernPDF{}.String(), 8)
	wantPages(t, "rubbish in front", "rubbish"+modernPDF{}.String(), 8)
	// The same table in all the ways that programs write it. 13 pieces before the pack push its place to a number with two bytes.
	places := func() (int, int) {
		text := modernPDF{}.String()
		return strings.Index(text, "5 0 obj"), strings.Index(text, "6 0 obj")
	}
	pack, table := places()
	plain := line(0, 0, 0) + line(2, 5, 0) + line(2, 5, 1) + line(0, 0, 0) + line(0, 0, 0) + line(1, pack, 0) + line(1, table, 0)
	const w = "/Size 7 /W [1 4 2] "

	for name, m := range map[string]modernPDF{
		"not compressed":         {table: plain, tableMore: w},
		"no prediction":          {table: zipped(plain), tableMore: w + "/Filter /FlateDecode"},
		"filter in a list":       {table: zipped(plain), tableMore: w + "/Filter [/FlateDecode] /DecodeParms [null]"},
		"prediction 1":           {table: zipped(plain), tableMore: w + "/Filter /FlateDecode /DecodeParms <</Predictor 1>>"},
		"prediction in a list":   {table: zipped(pngUp(plain, 7)), tableMore: w + "/Filter [/FlateDecode] /DecodeParms [<</Predictor 15 /Columns 7 /Colors 1 /BitsPerComponent 8>>]"},
		"index":                  {table: line(2, 5, 0) + line(2, 5, 1) + line(1, pack, 0), tableMore: w + "/Index [1 2 5 1]"},
		"too few lines":          {table: plain, tableMore: "/Size 9000000000000000000 /W [1 4 2]"},
		"cut line at the end":    {table: plain + "xyz", tableMore: "/Size 100 /W [1 4 2]"},
		"broken end of the pack": {table: zipped(plain)[:len(zipped(plain))-3], tableMore: w + "/Filter /FlateDecode"},
	} {
		text := m.String()

		// The table stands behind the pack, so its own place does not change.
		if strings.Index(text, "6 0 obj") != table {
			t.Fatalf("%s: the pieces moved", name)
		}

		wantPages(t, name, text, 8)
	}

	// Without a number for the kind, all pieces lie in the open.
	open := newPDF().piece(1, "<< /Pages << /Count 8 >> >>")
	at := open.text.Len()
	open.packedPiece(2, "/Root 1 0 R /Size 2 /W [0 2 0]", "\x00\x00"+string([]byte{byte(open.places[1] >> 8), byte(open.places[1])}))
	fmt.Fprintf(&open.text, "startxref\n%d\n%%%%EOF", at)
	wantPages(t, "no kind", open.String(), 8)

	for name, m := range map[string]modernPDF{
		"no widths": {table: plain, tableMore: "/Size 7"}, "two widths": {table: plain, tableMore: "/Size 7 /W [1 4]"}, "width 9": {table: plain, tableMore: "/Size 7 /W [1 9 2]"}, "widths that add up to 2": {table: plain, tableMore: "/Size 7 /W [6148914691236517206 6148914691236517206 6148914691236517206]"}, "width -1": {table: plain, tableMore: "/Size 7 /W [1 -1 2]"},
		"all widths 0": {table: plain, tableMore: "/Size 7 /W [0 0 0]"}, "widths are names": {table: plain, tableMore: "/Size 7 /W [/A /B /C]"}, "odd index": {table: plain, tableMore: w + "/Index [0 7 9]"}, "negative index": {table: plain, tableMore: w + "/Index [0 -7]"},
		"negative start": {table: plain, tableMore: w + "/Index [-1 7]"}, "index is a name": {table: plain, tableMore: w + "/Index /X"}, "no size": {table: plain, tableMore: "/W [1 4 2]"}, "another filter": {table: zipped(plain), tableMore: w + "/Filter /LZWDecode"},
		"two filters": {table: zipped(plain), tableMore: w + "/Filter [/FlateDecode /FlateDecode]"}, "not packed at all": {table: plain, tableMore: w + "/Filter /FlateDecode"},
		"prediction 2": {table: zipped(pngUp(plain, 7)), tableMore: w + "/Filter /FlateDecode /DecodeParms <</Predictor 2 /Columns 7>>"}, "three colours": {table: zipped(pngUp(plain, 7)), tableMore: w + "/Filter /FlateDecode /DecodeParms <</Predictor 12 /Columns 7 /Colors 3>>"},
		"gigantic columns": {table: zipped(pngUp(plain, 7)), tableMore: w + "/Filter /FlateDecode /DecodeParms <</Predictor 12 /Columns 9223372036854775807>>"}, "negative columns": {table: zipped(pngUp(plain, 7)), tableMore: w + "/Filter /FlateDecode /DecodeParms <</Predictor 12 /Columns -1>>"}, "no columns": {table: zipped(pngUp(plain, 7)), tableMore: w + "/Filter /FlateDecode /DecodeParms <</Predictor 12 /Columns 0>>"},
		"unknown row": {table: zipped("\x07" + pngUp(plain, 7)[1:]), tableMore: w + "/Filter /FlateDecode /DecodeParms <</Predictor 12 /Columns 7>>"},
		"kind 3":      {table: line(0, 0, 0) + line(2, 5, 0) + line(2, 5, 1) + line(0, 0, 0) + line(0, 0, 0) + line(3, pack, 0), tableMore: "/Size 6 /W [1 4 2]"}, "pack is taken away": {table: line(0, 0, 0) + line(2, 5, 0) + line(2, 5, 1) + line(0, 0, 0) + line(0, 0, 0) + line(0, pack, 0), tableMore: "/Size 6 /W [1 4 2]"},
	} {
		wantPages(t, name, m.String(), 0)
	}
}

// TestPDFPrediction has rows with each of the five ways to predict a byte. 400 rows of noise come before the 7 that matter. The ways 2, 3 and 4 look at the row
// above, so with only these, a single wrong byte anywhere spoils everything below it.
func TestPDFPrediction(t *testing.T) {
	text := modernPDF{}.String()
	pack, table := strings.Index(text, "5 0 obj"), strings.Index(text, "6 0 obj")
	random := rand.New(rand.NewSource(1))
	noise := make([]byte, 400*7)
	random.Read(noise)
	// The unused line 4 makes both ties for the place of the pack in the line below it, for example 0x0123. Its bytes are 4, 6 and 16.
	// The byte 01: left is 0, up is 6, corner is 4. 0 + 6 - 4 = 2 is as close to 0 as to 4, and then left has to win.
	// The byte 23: left is 1, up is 16, corner is 6. 1 + 16 - 6 = 11 is as close to 16 as to 6, and then up has to win.
	high := pack >> 8
	ties := 4<<16 | 6<<8 | (18 - 2*high)

	if high > 5 {
		t.Fatalf("the pack stands at %d, so the ties do not work", pack)
	}

	plain := string(noise) + line(0, 7, 9) + line(2, 5, 0) + line(2, 5, 1) + line(0, 200, 100) + line(0, ties, 250) + line(1, pack, 0) + line(1, table, 0)

	for _, kinds := range [][]int{{0, 1, 2, 3, 4}, {1, 2, 3, 4, 0}, {2, 3, 4, 0, 1}, {3, 4, 0, 1, 2}, {4, 0, 1, 2, 3}, {2, 3, 4}, {3}, {4}} {
		var out strings.Builder
		above := make([]byte, 7)

		for row := range len(plain) / 7 {
			kind := kinds[row%len(kinds)]
			out.WriteByte(byte(kind))
			now := []byte(plain[row*7 : row*7+7])

			for i, b := range now {
				var left, corner byte

				if i > 0 {
					left, corner = now[i-1], above[i-1]
				}

				switch kind {
				case 1:
					b -= left
				case 2:
					b -= above[i]
				case 3:
					b -= byte((int(left) + int(above[i])) / 2)
				case 4:
					b -= paeth(int(left), int(above[i]), int(corner))
				}

				out.WriteByte(b)
			}

			above = now
		}

		m := modernPDF{table: zipped(out.String()), tableMore: "/Index [100 400 0 7] /W [1 4 2] /Filter /FlateDecode /DecodeParms <</Predictor 15 /Columns 7>>"}
		wantPages(t, fmt.Sprint("kinds ", kinds), m.String(), 8)
	}
}

// paeth is written as the PNG standard describes it: the neighbour that is closest to left + above - corner.
func paeth(left, above, corner int) byte {
	guess := left + above - corner
	distance := func(n int) int { return max(guess-n, n-guess) }

	if distance(left) <= distance(above) && distance(left) <= distance(corner) {
		return byte(left)
	}

	if distance(above) <= distance(corner) {
		return byte(above)
	}

	return byte(corner)
}

// TestPDFPacks has packs of small pieces that are written a little differently or wrong.
func TestPDFPacks(t *testing.T) {
	const catalog, tree = "<</Pages 2 0 R>>", "<</Count 8>>"

	for name, row := range map[string]struct {
		pack, more string
		want       int
	}{
		"ordinary":              {"1 0 2 17 " + catalog + " " + tree, "/N 2 /First 9", 8},
		"other order":           {"2 17 1 0 " + catalog + " " + tree, "/N 2 /First 9", 8},
		"lines between":         {"1 0\r\n2 18\n" + catalog + "\r\n" + tree, "/N 2 /First 10", 8},
		"more pieces than used": {"9 0 1 2 2 19 " + "7 " + catalog + " " + tree, "/N 3 /First 13", 8},
		"piece is missing":      {"1 0 3 17 " + catalog + " " + tree, "/N 2 /First 9", 0},
		"N too small":           {"1 0 2 17 " + catalog + " " + tree, "/N 1 /First 9", 0},
		"N gigantic":            {"1 0 2 17 " + catalog + " " + tree, "/N 9000000000000000000 /First 9", 8},
		"no N":                  {"1 0 2 17 " + catalog + " " + tree, "/First 9", 0},
		"no First":              {"1 0 2 17 " + catalog + " " + tree, "/N 2", 0},
		"First outside":         {"1 0 2 17 " + catalog + " " + tree, "/N 2 /First 9000000000000000000", 0},
		"negative First":        {"1 0 2 17 " + catalog + " " + tree, "/N 2 /First -9", 0},
		"place outside":         {"1 0 2 9223372036854775807 " + catalog + " " + tree, "/N 2 /First 26", 0},
		"negative place":        {"1 0 2 -5 " + catalog + " " + tree, "/N 2 /First 9", 0},
	} {
		wantPages(t, name, modernPDF{pack: row.pack, packMore: row.more}.String(), row.want)
	}

	// The 8 is the very last byte. In a pack nothing can come behind it, so it is no cut number.
	last := "1 0 2 29 <</Pages <</Count 2 0 R>> >> 8"
	wantPages(t, "number at the very end", modernPDF{pack: last, packMore: "/N 2 /First 9"}.String(), 8)

	// The length can be a piece of its own, and a stream can begin after two bytes or one.
	for _, end := range []string{"\n", "\r\n", "\r"} {
		p := newPDF().piece(3, "49").piece(5, "<</N 2 /First 9 /Length 3 0 R>>stream"+end+"1 0 2 17 "+catalog+" "+tree+"            \nendstream")
		place := p.text.Len()
		p.packedPiece(6, "/Root 1 0 R /Size 7 /W [1 4 2]", line(0, 0, 0)+line(2, 5, 0)+line(2, 5, 1)+line(1, p.places[3], 0)+line(0, 0, 0)+line(1, p.places[5], 0))
		fmt.Fprintf(&p.text, "startxref\n%d\n%%%%EOF", place)
		wantPages(t, fmt.Sprintf("stream%q", end), p.String(), 8)
	}

	// The same with compressed bytes, where a single byte too much would spoil everything. The length is far too large, and the file ends before it.
	for _, end := range []string{"\n", "\r\n", "\r"} {
		p := newPDF()
		start := p.text.Len()
		p.text.WriteString("5 0 obj <</N 2 /First 9 /Filter /FlateDecode /Length 5000>>stream" + end + zipped("1 0 2 17 "+catalog+" "+tree) + "\nendstream\n")
		place := p.text.Len()
		p.packedPiece(6, "/Root 1 0 R /Size 6 /W [1 4 2]", line(0, 0, 0)+line(2, 5, 0)+line(2, 5, 1)+line(0, 0, 0)+line(0, 0, 0)+line(1, start, 0))
		fmt.Fprintf(&p.text, "startxref\n%d\n%%%%EOF", place)
		wantPages(t, fmt.Sprintf("compressed stream%q", end), p.String(), 8)
	}

	// The catalog is in one pack and the page tree in another.
	two := newPDF().packedPiece(5, "/N 1 /First 4", "1 0 "+catalog).packedPiece(7, "/N 1 /First 4", "2 0 "+tree)
	place := two.text.Len()
	two.packedPiece(6, "/Root 1 0 R /Size 8 /W [1 4 2]", line(0, 0, 0)+line(2, 5, 0)+line(2, 7, 0)+line(0, 0, 0)+line(0, 0, 0)+line(1, two.places[5], 0)+line(0, 0, 0)+line(1, two.places[7], 0))
	fmt.Fprintf(&two.text, "startxref\n%d\n%%%%EOF", place)
	wantPages(t, "two packs", two.String(), 8)
}

// TestPDFMixedTables has files that were changed by old and new programs, and files made for both.
func TestPDFMixedTables(t *testing.T) {
	// An old file, changed by a new program: the page tree is replaced through a compressed table.
	p := newPDF().piece(1, "<< /Pages 2 0 R >>").piece(2, "<< /Count 8 >>").end("/Root 1 0 R")
	old := p.table
	p.piece(2, "<< /Count 9 >>")
	place := p.text.Len()
	p.packedPiece(3, fmt.Sprintf("/Root 1 0 R /Size 4 /Index [2 1] /W [1 4 2] /Prev %d", old), line(1, p.places[2], 0))
	fmt.Fprintf(&p.text, "startxref\n%d\n%%%%EOF", place)
	wantPages(t, "old, then new", p.String(), 9)

	// A new file, changed by an old program.
	n := newPDF()
	n.text.Reset()
	n.text.WriteString(modernPDF{}.String())
	n.table = strings.Index(n.String(), "6 0 obj")
	wantPages(t, "new, then old", n.piece(2, "<< /Count 9 >>").end("/Root 1 0 R").String(), 9)

	// Made for both: the old table calls the pieces 1 and 2 free, and /XRefStm leads to the compressed table that has them.
	both := func(xrefstm string) string {
		h := newPDF()
		h.text.Reset()
		h.text.WriteString(modernPDF{}.String())
		stream := strings.Index(h.String(), "6 0 obj")
		table := h.text.Len()
		fmt.Fprintf(&h.text, "xref\n0 3\n0000000000 65535 f \n0000000000 00001 f \n0000000000 00001 f \ntrailer\n<< /Root 1 0 R /XRefStm %s >>\nstartxref\n%d\n%%%%EOF", strings.ReplaceAll(xrefstm, "HERE", fmt.Sprint(stream)), table)

		return h.String()
	}
	wantPages(t, "for old and new programs", both("HERE"), 8)
	wantPages(t, "wrong XRefStm", both("5"), 0)
	good := newPDF().piece(1, "<< /Pages << /Count 8 >> >>").end("/Root 1 0 R /XRefStm 5").String()
	wantPages(t, "wrong XRefStm, but the old table has everything", good, 8)
}

// TestPDFManySections: one table with 15,000 sections is allowed, but a file with 100,000 in all its tables is not read to the end.
func TestPDFManySections(t *testing.T) {
	for tables, want := range map[int]int{3: 8, 8: 0} {
		p := newPDF()
		p.text.Reset()
		p.text.WriteString(modernPDF{}.String())
		last := strings.Index(p.String(), "6 0 obj")

		for range tables {
			place := p.text.Len()
			p.packedPiece(8, fmt.Sprintf("/Root 1 0 R /W [1 4 2] /Prev %d /Index [%s]", last, strings.Repeat("9 0 ", 15_000)), "")
			last = place
		}

		fmt.Fprintf(&p.text, "startxref\n%d\n%%%%EOF", last)
		wantPages(t, fmt.Sprint(tables, " tables"), p.String(), want)
	}
}

func TestPDFStreamsHostile(t *testing.T) {
	zeros := zipped(strings.Repeat("\x00", 64<<20))
	const w = "/Size 9000000000000000000 /W [1 4 2] /Filter /FlateDecode "
	// Each table is allowed alone, but not all of them together.
	many := newPDF()
	table := zipped(strings.Repeat("\x00", 10<<20))
	last := 0

	for range 40 {
		place := many.text.Len()
		many.packedPiece(1, fmt.Sprintf("%s /Prev %d", w, last), table)
		last = place
	}

	fmt.Fprintf(&many.text, "startxref\n%d\n%%%%EOF", last)
	inItself := newPDF()
	place := inItself.text.Len()
	inItself.packedPiece(6, "/Root 1 0 R /Size 7 /W [1 4 2]", line(0, 0, 0)+line(2, 5, 0)+line(2, 5, 1)+line(0, 0, 0)+line(0, 0, 0)+line(2, 5, 0))
	fmt.Fprintf(&inItself.text, "startxref\n%d\n%%%%EOF", place)

	for name, content := range map[string]string{
		"64 MB behind 64 KB as a table": modernPDF{table: zeros, tableMore: w}.String(), "64 MB behind 64 KB as a pack": modernPDF{pack: strings.Repeat("\x00", 64<<20), packMore: "/N 2 /First 9"}.String(),
		"40 large tables": many.String(), "a pack in itself": inItself.String(),
		"a million sections": modernPDF{table: line(0, 0, 0), tableMore: "/Size 7 /W [1 4 2] /Index [" + strings.Repeat("0 0 ", 15_000) + "]"}.String(),
		"length outside":     strings.ReplaceAll(modernPDF{}.String(), "/Length ", "/Length 99999999"), "negative length": strings.ReplaceAll(modernPDF{}.String(), "/Length ", "/Length -"),
		"no stream": strings.ReplaceAll(modernPDF{}.String(), "\nstream\n", "\nstreem\n"),
	} {
		var before, after runtime.MemStats
		runtime.GC()
		runtime.ReadMemStats(&before)
		start := time.Now()
		wantPages(t, name, content, 0)
		runtime.ReadMemStats(&after)

		// Reading up to 16 MB into a growing slice passes several times that much through the memory.
		if used, took := (after.TotalAlloc-before.TotalAlloc)>>20, time.Since(start); used > 150 || took > 10*time.Second {
			t.Errorf("%s: %d MB of memory in %v", name, used, took)
		}
	}
}

func TestPDFCompressedDamagedAnywhere(t *testing.T) {
	random := rand.New(rand.NewSource(1))

	for name, whole := range map[string]string{"compressed": modernPDF{}.String(), "readable": modernPDF{filter: func(s string) string { return s }}.String()} {
		wantPages(t, name, whole, 8)

		for i := range len(whole) {
			damaged := []byte(whole)
			damaged[i] = byte(random.Intn(256))

			for _, content := range []string{string(damaged), whole[:i]} {
				if _, err := readPDF(t, content, bookfile.DefaultLimits()); err != nil {
					t.Errorf("%s, place %d: error %v, want none", name, i, err)
				}
			}
		}
	}
}

func TestPDFCompressedStorageFailsAnywhere(t *testing.T) {
	random := rand.New(rand.NewSource(1))
	noise := make([]byte, 3000)
	random.Read(noise)
	first, second := "<< /Pages 2 0 R >>", "<< /Count 8 >>"
	pack := fmt.Sprintf("1 0 2 %d %s %s", len(first)+1, first, second)
	content := modernPDF{pack: pack + string(noise), packMore: "/N 2 /First 9"}.String()
	limits := bookfile.DefaultLimits()
	limits.Block, limits.Blocks = 100, 4
	file := openBook(t, t.Context(), fakeBook(content), limits)
	info, err := meta.PDF(file)
	storeOK(t, err)
	storeWant(t, info.Pages, 8)
	questions := file.Usage().Questions

	if questions < 40 {
		t.Fatalf("only %d questions, so this test looks at too little", questions)
	}

	for good := range questions {
		fake := fakeBook(content)
		fake.setSequence("ReadAt", append(make([]fakePlan, good), fakePlan{err: errStorage, remaining: -1})...)
		_, err := meta.PDF(openBook(t, t.Context(), fake, limits))
		wantNoBlame(t, err, errStorage)
	}
}
