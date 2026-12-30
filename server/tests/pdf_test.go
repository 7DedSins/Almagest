package tests

import (
	"fmt"
	"math/rand"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/7DedSins/Almagest/server/internal/bookfile"
	"github.com/7DedSins/Almagest/server/internal/format"
	"github.com/7DedSins/Almagest/server/internal/meta"
	"github.com/7DedSins/Almagest/server/internal/scan"
	"github.com/7DedSins/Almagest/server/internal/store"
)

// pdfBuilder writes a PDF piece by piece and remembers where each piece begins.
type pdfBuilder struct {
	text   strings.Builder
	places map[int]int // The pieces since the last table.
	table  int         // The place of the last table.
	line   string      // The two bytes that end a line of the table, " \n" when empty.
}

func newPDF() *pdfBuilder {
	p := &pdfBuilder{places: map[int]int{}}
	p.text.WriteString("%PDF-1.4\n%\xe2\xe3\xcf\xd3\n")

	return p
}

func (p *pdfBuilder) piece(number int, body string) *pdfBuilder {
	p.places[number] = p.text.Len()
	fmt.Fprintf(&p.text, "%d 0 obj\n%s\nendobj\n", number, body)

	return p
}

// end writes a table for the pieces since the last one, and the end of the file. more goes into the last dictionary.
func (p *pdfBuilder) end(more string) *pdfBuilder {
	if p.line == "" {
		p.line = " \n"
	}

	old := p.table
	p.table = p.text.Len()
	p.text.WriteString("xref\n")

	if old == 0 {
		p.text.WriteString("0 1\n0000000000 65535 f" + p.line)
	}

	numbers := make([]int, 0, len(p.places))

	for number := range p.places {
		numbers = append(numbers, number)
	}

	slices.Sort(numbers)

	for _, number := range numbers {
		fmt.Fprintf(&p.text, "%d 1\n%010d 00000 n%s", number, p.places[number], p.line)
	}

	if old != 0 {
		more += fmt.Sprintf(" /Prev %d", old)
	}

	fmt.Fprintf(&p.text, "trailer\n<< /Size 10 %s >>\nstartxref\n%d\n%%%%EOF\n", more, p.table)
	p.places = map[int]int{}

	return p
}

func (p *pdfBuilder) String() string { return p.text.String() }

// pagesPDF is an ordinary PDF with this number of pages in its page tree.
func pagesPDF(count string) string {
	return newPDF().piece(1, "<< /Type /Catalog /Pages 2 0 R >>").piece(2, "<< /Type /Pages /Kids [3 0 R] /Count "+count+" >>").piece(3, "<< /Type /Page >>").end("/Root 1 0 R").String()
}

func readPDF(t *testing.T, content string, limits bookfile.Limits) (meta.Info, error) {
	t.Helper()

	return meta.PDF(openBook(t, t.Context(), fakeBook(content), limits))
}

func wantPages(t *testing.T, name, content string, want int) {
	t.Helper()
	info, err := readPDF(t, content, bookfile.DefaultLimits())

	if err != nil || info.Pages != want {
		t.Errorf("%s: %d pages, error %v, want %d and no error", name, info.Pages, err, want)
	}
}

func TestPDFPages(t *testing.T) {
	for count, want := range map[string]int{
		"1": 1, "292": 292, "+12": 12, "100000": 100_000, "100001": 0, "0": 0, "-5": 0, "99999999999999999999": 0, "3.0": 0, "(3)": 0, "/3": 0, "null": 0, "true": 0, "": 0,
		"007": 7, "3%comment\n": 3, "3/X/Y": 3, "3 /X": 0, "5 0 R": 0, "12 0 obj": 0,
	} {
		wantPages(t, "Count "+count, pagesPDF(count), want)
	}

	// Everything may be another piece, also the number itself.
	far := newPDF().piece(1, "7 0 R").piece(7, "<< /Pages 8 0 R >>").piece(8, "9 0 R").piece(9, "<< /Count 4 0 R >>").piece(4, "55").end("/Root 1 0 R")
	wantPages(t, "from piece to piece", far.String(), 55)
	wantPages(t, "all in one", newPDF().end("/Root << /Pages << /Count 3 >> >>").String(), 3)

	for name, content := range map[string]string{
		"no root":        newPDF().piece(1, "<< /Pages 2 0 R >>").end("").String(),
		"root is a list": newPDF().piece(1, "[ 1 ]").end("/Root 1 0 R").String(),
		"root is gone":   newPDF().piece(1, "<< >>").end("/Root 5 0 R").String(),
		"no pages":       newPDF().piece(1, "<< /Type /Catalog >>").end("/Root 1 0 R").String(),
		"only a mark":    "%PDF-1.7", "nothing": "", "a text": strings.Repeat("startxref 5 ", 100),
	} {
		wantPages(t, name, content, 0)
	}
}

// TestPDFOddWriting has everything that the format allows in front of the one thing that we want.
func TestPDFOddWriting(t *testing.T) {
	for name, before := range map[string]string{
		"nothing": "", "strings": `/A (one) /B (two \( three) /C (four (five) six) /D (\\) /E (\)\051) /F ()`, "line in a string": "/A (a\\\nb\nc)", "percent in a string": "/A (100% >> /Pages 9 0 R)",
		"hex": "/A <48656C6C6F> /B <48 65 6\nC> /C <> /D <4>", "names": "/A /B/C/D /#41 /x /Bad# /y /E#zz 1", "numbers": "/A 1 /B -.5 /C 4. /D +3 /E .5 /F 0 /G -0",
		"lists": "/A [1 2 0 R (x) [/B <</C 1>>] null true false] /B[]", "words": "/A null/B true/C false", "comments": "% a comment >> /Pages 9 0 R\r/A 1 %another\n", "spaces": "\x00\t\f\r\n/A\x0c1\x00",
		"many lists side by side": "/A [" + strings.Repeat("[] ", 60) + "]", "one bracket": `/A (a \( b)`, "the other bracket": `/A (a \) b)`,
		"two numbers are no piece": "/A [1 2 3 0 R 4] /B 7", "the first one counts": "/Pages 2 0 R /Other 1", "deep": "/A " + strings.Repeat("[", 49) + strings.Repeat("]", 49),
		"numbers before R": "/A [12 0 R 0 0 R]", "octal": `/A (\0 \12 \1234 \9 \q)`,
	} {
		content := newPDF().piece(1, "<<"+before+" /Pages 2 0 R >>").piece(2, "<</Count 8>>").piece(9, "<</Count 1>>").end("/Root 1 0 R").String()

		if name == "the first one counts" {
			content = strings.Replace(content, "/Other 1 /Pages 2", "/Other 1 /Pages 9", 1)
		}

		wantPages(t, name, content, 8)
	}

	wantPages(t, "name with a number", newPDF().piece(1, "<</#50ag#65s 2 0 R>>").piece(2, "<</Count 8>>").end("/Root 1 0 R").String(), 8)

	// Each of these is wrong in a way that makes the piece unreadable.
	for name, before := range map[string]string{
		"open string": "/A (", "open hex": "/A <48", "wrong hex": "/A <4x>", "key is no name": "1 2", "no value": "/A", "unknown word": "/A foo", "wrong bracket": "/A [1 >>", "too deep": "/A " + strings.Repeat("[", 50) + strings.Repeat("]", 50),
		"two signs": "/A --5", "two dots": "/A 1.2.3", "only a sign": "/A +", "exponent": "/A 1e5", "infinity": "/A inf",
	} {
		wantPages(t, name, newPDF().piece(1, "<<"+before+" /Pages 2 0 R >>").piece(2, "<</Count 8>>").end("/Root 1 0 R").String(), 0)
	}
}

// TestPDFTables has files that were changed later, and tables that are written a little wrong.
func TestPDFTables(t *testing.T) {
	first := func() *pdfBuilder {
		return newPDF().piece(1, "<< /Pages 2 0 R >>").piece(2, "<< /Count 8 >>").end("/Root 1 0 R")
	}
	wantPages(t, "changed later", first().piece(2, "<< /Count 9 >>").end("/Root 1 0 R").String(), 9)
	wantPages(t, "changed twice", first().piece(2, "<< /Count 9 >>").end("/Root 1 0 R").piece(5, "(x)").end("/Root 1 0 R").String(), 9)
	wantPages(t, "root only in the old one", first().piece(2, "<< /Count 9 >>").end("").String(), 9)
	wantPages(t, "new root", first().piece(3, "<< /Pages << /Count 4 >> >>").end("/Root 3 0 R").String(), 4)

	freed := first()
	freed.table = freed.text.Len()
	fmt.Fprintf(&freed.text, "xref\n2 1\n0000000000 00001 f \ntrailer\n<< /Root 1 0 R /Prev %d >>\nstartxref\n%d\n%%%%EOF", strings.Index(freed.String(), "xref"), freed.table)
	wantPages(t, "taken away later", freed.String(), 0)

	// A line with one byte at its end instead of two.
	short := newPDF()
	short.line = "\n"
	wantPages(t, "short lines", short.piece(1, "<< /Pages 2 0 R >>").piece(2, "<< /Count 8 >>").end("/Root 1 0 R").String(), 8)
	short = newPDF()
	short.line = "\r\n"
	wantPages(t, "windows lines", short.piece(1, "<< /Pages 2 0 R >>").piece(2, "<< /Count 8 >>").end("/Root 1 0 R").String(), 8)

	table := func(lines string) string {
		p := newPDF().piece(1, "<< /Pages 2 0 R >>").piece(2, "<< /Count 8 >>")
		text := fmt.Sprintf(lines, p.places[1], p.places[2])

		return p.String() + "xref" + text + "trailer<</Root 1 0 R>>startxref " + fmt.Sprint(p.text.Len()) + "\r%%EOF"
	}
	wantPages(t, "one section", table("\n0 3\n0000000000 65535 f \n%010d 00000 n \n%010d 00000 n \n"), 8)
	wantPages(t, "spaces", table("  \r\n 0  3 \r\n0000000000 65535 f\r\n%010d 00000 n\r\n%010d 00000 n\r\n  "), 8)
	wantPages(t, "short lines in one section", table("\n0 3\n0000000000 65535 f\n%010d 00000 n\n%010d 00000 n\n"), 8)
	wantPages(t, "begins with 1 and means 0", table("\n1 3\n0000000000 65535 f \n%010d 00000 n \n%010d 00000 n \n"), 8)
	wantPages(t, "begins with 1", table("\n1 2\n%010d 00000 n \n%010d 00000 n \n"), 8)
	// The same line can stand for another piece than 0 when the section does not begin with 1.
	odd := newPDF().piece(1, "<< /Pages 4 0 R >>").piece(4, "<< /Count 8 >>")
	places := odd.places
	fmt.Fprintf(&odd.text, "xref\n1 1\n%010d 00000 n \n3 2\n0000000000 65535 f \n%010d 00000 n \ntrailer<</Root 1 0 R>>startxref %d %%%%EOF", places[1], places[4], odd.text.Len())
	wantPages(t, "free line of piece 3", odd.String(), 8)
	wantPages(t, "empty section", table("\n5 0\n1 2\n%010d 00000 n \n%010d 00000 n \n"), 8)
	wantPages(t, "wrong place", table("\n1 2\n%010d 00000 n \n%011d 0000 n \n"), 0)
	wantPages(t, "letters in a line", table("\n1 2\n%010d 00000 x \n%010d 00000 n \n"), 0)
	wantPages(t, "too many lines", table("\n1 9000000000000000000\n%010d 00000 n \n%010d 00000 n \n"), 0)
	wantPages(t, "a billion lines", table("\n1 1000000000\n%010d 00000 n \n%010d 00000 n \n"), 0)
	wantPages(t, "negative count", table("\n1 -2\n%010d 00000 n \n%010d 00000 n \n"), 0)
	wantPages(t, "negative first", table("\n-1 4\n%010d 00000 n \n%010d 00000 n \n"), 0)
	// The line for piece 2 leads to piece 1, which also has a Count. Nobody may take the wrong piece.
	wrong := newPDF().piece(1, "<< /Pages 2 0 R /Count 5 >>").piece(2, "<< /Count 8 >>")
	wrong.places[2] = wrong.places[1]
	wantPages(t, "place of another piece", wrong.end("/Root 1 0 R").String(), 0)

	// Rubbish in front: some programs count from the mark, and some from the first byte.
	good := pagesPDF("8")
	wantPages(t, "rubbish, counted from the mark", strings.Repeat("x", 500)+good, 8)
	moved := newPDF()
	moved.text.Reset()
	moved.text.WriteString("rubbish\n%PDF-1.4\n")
	wantPages(t, "rubbish, counted from the start", moved.piece(1, "<< /Pages 2 0 R >>").piece(2, "<< /Count 8 >>").end("/Root 1 0 R").String(), 8)
	wantPages(t, "mark too late", strings.Repeat("x", 1024)+good, 0)
	wantPages(t, "words after the end", good+strings.Repeat("\n", 1900), 8)
	wantPages(t, "too much after the end", good+strings.Repeat("\n", 3000), 0)
	wantPages(t, "end twice", good+"startxref\nnothing", 0)
}

// TestPDFLongPiece: a piece can be longer than the first read of 4 KB, but not longer than 64 KB.
func TestPDFLongPiece(t *testing.T) {
	for size, want := range map[int]int{4000: 8, 5000: 8, 60_000: 8, 70_000: 0} {
		content := newPDF().piece(1, "<< /A ("+strings.Repeat("x", size)+") /Pages 2 0 R >>").piece(2, "<< /Count 8 >>").end("/Root 1 0 R").String()
		wantPages(t, fmt.Sprint(size, " bytes"), content, want)
	}
}

// TestPDFCutNumber: the first read of 4 KB ends in the middle of the number 55.
func TestPDFCutNumber(t *testing.T) {
	spaces := strings.Repeat(" ", 4096-len("4 0 obj\n")-1)
	content := newPDF().piece(1, "<< /Pages << /Count 4 0 R >> >>").piece(4, spaces+"55").end("/Root 1 0 R").String()
	wantPages(t, "cut in the middle", content, 55)
}

// TestPDFHostile has files that were made to keep the program busy.
func TestPDFHostile(t *testing.T) {
	loop := newPDF().piece(1, "<< /Pages 2 0 R >>").piece(2, "3 0 R").piece(3, "2 0 R").end("/Root 1 0 R").String()
	self := newPDF().piece(1, "1 0 R").end("/Root 1 0 R").String()
	round := newPDF().piece(1, "<< /Pages 2 0 R >>").piece(2, "<< /Count 8 >>").end("/Root 1 0 R").String()
	round = strings.Replace(round, "/Size 10", fmt.Sprintf("/Prev %d", strings.Index(round, "xref")), 1)
	many := newPDF().piece(1, "<< /Pages 2 0 R >>").piece(2, "<< /Count 8 >>").end("/Root 1 0 R")

	for range 48 {
		many.piece(7, "null").end("/Root 1 0 R")
	}

	wantPages(t, "49 tables", many.String(), 8)

	for range 3 {
		many.piece(7, "null").end("/Root 1 0 R")
	}

	// The oldest tables are not read any more, and pieces 1 and 2 are only there.
	wantPages(t, "52 tables", many.String(), 0)
	wantPages(t, "a table that leads to itself", round, 8)
	brackets := func(open string) string {
		return newPDF().piece(1, "<< /A "+strings.Repeat(open, 30_000)).end("/Root 1 0 R").String()
	}
	sections := newPDF()
	place := sections.text.Len()
	sections.text.WriteString("xref\n" + strings.Repeat("5 0\n", 500_000) + "trailer <</Root<</Pages<</Count 8>>>>>>\nstartxref\n" + fmt.Sprint(place) + "\n%%EOF")

	for name, content := range map[string]string{
		"in a circle": loop, "leads to itself": self, "open lists": brackets("["), "open dictionaries": brackets("<</A "), "open strings": brackets("("), "half pieces": brackets("1 0 "), "half a million sections": sections.String(),
		"startxref everywhere": "%PDF-1.4\n" + strings.Repeat("startxref 9\n", 100_000), "a table of nothing": "%PDF-1.4\nxref\n" + strings.Repeat(" ", 1_000_000) + "startxref 9\n%%EOF",
		"place outside": strings.Replace(pagesPDF("8"), "startxref\n", "startxref\n9999", 1), "negative place": strings.Replace(pagesPDF("8"), "startxref\n", "startxref\n-", 1),
	} {
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		start := time.Now()
		wantPages(t, name, content, 0)
		runtime.ReadMemStats(&after)

		if used, took := (after.TotalAlloc-before.TotalAlloc)>>20, time.Since(start); used > 60 || took > 5*time.Second {
			t.Errorf("%s: %d MB of memory in %v", name, used, took)
		}
	}
}

// TestPDFDamagedAnywhere changes every byte once and cuts the file at every place. There is never an error, because other programs may repair such a file.
func TestPDFDamagedAnywhere(t *testing.T) {
	whole := newPDF().piece(1, "<< /Type /Catalog /Pages 2 0 R /A [1 (x\\)) <41>] >>").piece(2, "<< /Count 8 >>").end("/Root 1 0 R").piece(2, "<< /Count 9 >>").end("/Root 1 0 R").String()
	random := rand.New(rand.NewSource(1))
	unknown := 0

	for i := range len(whole) {
		damaged := []byte(whole)
		damaged[i] = byte(random.Intn(256))

		for _, content := range []string{string(damaged), whole[:i]} {
			info, err := readPDF(t, content, bookfile.DefaultLimits())

			if err != nil {
				t.Errorf("place %d: error %v, want none", i, err)
			}

			if info.Pages == 0 {
				unknown++
			}
		}
	}

	if unknown < len(whole) {
		t.Errorf("only %d of %d files were not understood, so this test looks at too little", unknown, 2*len(whole))
	}
}

// largePDF has its catalog at the start, its page tree in the middle and its table at the end, with 2 MB of pictures in between.
func largePDF() string {
	pictures := strings.Repeat("0123456789abcdef", 1<<16)

	return newPDF().piece(1, "<< /Pages 2 0 R >>").piece(5, "("+pictures+")").piece(2, "<< /Count 8 >>").piece(6, "("+pictures+")").end("/Root 1 0 R").String()
}

func TestPDFStorageFailsAnywhere(t *testing.T) {
	limits := bookfile.DefaultLimits()
	limits.Block, limits.Blocks = 100, 4
	content := largePDF()
	file := openBook(t, t.Context(), fakeBook(content), limits)
	info, err := meta.PDF(file)
	storeOK(t, err)
	storeWant(t, info.Pages, 8)
	questions := file.Usage().Questions

	if questions < 20 {
		t.Fatalf("only %d questions, so this test looks at too little", questions)
	}

	for good := range questions {
		fake := fakeBook(content)
		fake.setSequence("ReadAt", append(make([]fakePlan, good), fakePlan{err: errStorage, remaining: -1})...)
		file := openBook(t, t.Context(), fake, limits)
		info, err := meta.PDF(file)
		wantNoBlame(t, err, errStorage)

		if asked := file.Usage().Questions; asked != good+1 || info.Pages != 0 {
			t.Errorf("after the error at question %d, %d were asked, and the answer was %d pages", good+1, asked, info.Pages)
		}
	}

	// When the reader has read too much, it is no error. The number of pages is simply unknown.
	limits.Read = 1000
	info, err = readPDF(t, content, limits)

	if err != nil || info.Pages != 0 {
		t.Errorf("over the limit: %d pages, error %v, want 0 and no error", info.Pages, err)
	}
}

// TestReadPDF goes the whole way into the catalog and back out to --books.
func TestReadPDF(t *testing.T) {
	r := newReadTest(t, testDir(t), format.Ebook, slowDoor())
	r.fake.write("Maths.pdf", largePDF(), sourceStamp)
	r.fake.write("Odd.pdf", "%PDF-1.7 nothing else", sourceStamp)
	r.fake.write("Emma.epub", goodBook, sourceStamp)
	r.list(t)
	report, err := scan.Read(t.Context(), r.c, r.gate, r.covers, nil)
	storeOK(t, err)
	// The odd file is no bad book. Another program may well read it.
	wantRead(t, report, 3, 3, "", "")
	titles, err := r.c.Titles(t.Context(), "memory")
	storeOK(t, err)
	storeWant(t, titles, []store.TitledFile{{Title: "Emma", Path: "Emma.epub", Authors: []string{}}, {Title: "Maths", Path: "Maths.pdf", Authors: []string{}, Pages: 8}, {Title: "Odd", Path: "Odd.pdf", Authors: []string{}}})
	snapshotValue(t, r.db.QueryRow("SELECT group_concat(COALESCE(page_count, 'none'), ' ') FROM (SELECT e.page_count FROM editions e JOIN edition_files ef ON ef.edition_id = e.id JOIN files f ON f.id = ef.file_id ORDER BY f.path)"), "none 8 none")

	// The next version of the file has other pages, the one after it cannot be understood, and the last one is a web page.
	for _, step := range []struct {
		content string
		want    int
		bad     string
	}{{pagesPDF("12"), 12, ""}, {"<html>no pdf</html>", 12, "Maths.pdf"}, {"%PDF-1.7", 0, ""}} {
		r.fake.write("Maths.pdf", step.content, sourceStamp)
		r.list(t)
		report, err := scan.Read(t.Context(), r.c, r.gate, r.covers, nil)
		storeOK(t, err)
		wantRead(t, report, 1, 1, step.bad, "")
		titles, err := r.c.Titles(t.Context(), "memory")
		storeOK(t, err)
		storeWant(t, titles[1].Pages, step.want)
	}
}

// TestPDFQuestions: a PDF of 2 MB costs one question for the page tree in the middle, besides the start and the end that are read anyway.
func TestPDFQuestions(t *testing.T) {
	file := openBook(t, t.Context(), fakeBook(largePDF()), bookfile.DefaultLimits())
	_, err := file.QuickHash()
	storeOK(t, err)
	info, err := meta.PDF(file)
	storeOK(t, err)

	if usage := file.Usage(); info.Pages != 8 || usage.Questions > 4 {
		t.Errorf("%d pages with %+v, want 8 with at most 4 questions", info.Pages, usage)
	}
}
