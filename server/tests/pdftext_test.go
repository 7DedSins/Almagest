package tests

import (
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/7DedSins/Almagest/server/internal/bookfile"
	"github.com/7DedSins/Almagest/server/internal/format"
	"github.com/7DedSins/Almagest/server/internal/meta"
	"github.com/7DedSins/Almagest/server/internal/scan"
	"github.com/7DedSins/Almagest/server/internal/store"
)

// xmp puts elements into the XML text that new programs add to a PDF.
func xmp(elements string) string {
	return `<?xpacket begin="" id="W5M0MpCehiHzreSzNTczkc9d"?><x:xmpmeta xmlns:x="adobe:ns:meta/"><rdf:RDF xmlns:rdf="http://www.w3.org/1999/02/22-rdf-syntax-ns#">
		<rdf:Description rdf:about="" xmlns:dc="http://purl.org/dc/elements/1.1/" xmlns:pdf="http://ns.adobe.com/pdf/1.3/">` + elements + `</rdf:Description></rdf:RDF></x:xmpmeta><?xpacket end="w"?>`
}

func xmpTitle(title string) string {
	return `<dc:title><rdf:Alt><rdf:li xml:lang="x-default">` + title + `</rdf:li></rdf:Alt></dc:title>`
}

func xmpAuthors(names ...string) string {
	return "<dc:creator><rdf:Seq><rdf:li>" + strings.Join(names, "</rdf:li><rdf:li>") + "</rdf:li></rdf:Seq></dc:creator>"
}

// textPDF is a PDF of 8 pages with this XML text and this information dictionary. Both may be "". catalog goes into the first piece.
func textPDF(xml, info, catalog string) string {
	p := newPDF()
	trailer := "/Root 1 0 R"

	if xml != "" {
		p.packedPiece(4, "/Type /Metadata /Subtype /XML", xml)
		catalog += " /Metadata 4 0 R"
	}

	if info != "" {
		p.piece(5, info)
		trailer += " /Info 5 0 R"
	}

	return p.piece(1, "<< /Pages 2 0 R "+catalog+" >>").piece(2, "<< /Count 8 >>").end(trailer).String()
}

func wantPDF(t *testing.T, name, content string, want meta.Info) {
	t.Helper()
	got, err := readPDF(t, content, bookfile.DefaultLimits())

	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("%s:\ngot  %+v, error %v\nwant %+v", name, got, err, want)
	}
}

func people(names ...string) []meta.Person {
	var list []meta.Person

	for _, name := range names {
		list = append(list, meta.Person{Name: name, Role: "author"})
	}

	return list
}

func TestPDFTitles(t *testing.T) {
	const info = "<< /Title (Old Title) /Author (Old Author) /Creator (LaTeX) >>"

	for name, row := range map[string]struct {
		xml, info, catalog string
		want               meta.Info
	}{
		"nothing": {"", "", "", meta.Info{}}, "only the old list": {"", info, "", meta.Info{Title: "Old Title", SortTitle: "Old Title", People: people("Old Author")}},
		"only xmp":                 {xmp(xmpTitle("The New") + xmpAuthors("Ann One", "Bob Two", "Ann One")), "", "", meta.Info{Title: "The New", SortTitle: "New, The", People: people("Ann One", "Bob Two")}},
		"xmp comes first":          {xmp(xmpTitle("New") + xmpAuthors("Ann One")), info, "", meta.Info{Title: "New", SortTitle: "New", People: people("Ann One")}},
		"xmp has only the title":   {xmp(xmpTitle("New")), info, "", meta.Info{Title: "New", SortTitle: "New", People: people("Old Author")}},
		"xmp has only the author":  {xmp(xmpAuthors("Ann One")), info, "", meta.Info{Title: "Old Title", SortTitle: "Old Title", People: people("Ann One")}},
		"everything twice":         {xmp(xmpTitle("One") + xmpTitle("Two") + "<dc:language>en</dc:language><dc:language>de</dc:language>"), "", "", meta.Info{Title: "One", SortTitle: "One", Language: "en"}},
		"language und":             {xmp(xmpTitle("One") + "<dc:language>und</dc:language>"), "", "", meta.Info{Title: "One", SortTitle: "One"}},
		"bad title in xmp":         {xmp(xmpTitle("Microsoft Word - x.doc") + xmpAuthors("admin")), info, "", meta.Info{Title: "Old Title", SortTitle: "Old Title", People: people("Old Author")}},
		"both bad":                 {xmp(xmpTitle("untitled") + xmpAuthors("", "User")), "<</Title (book.pdf) /Author (a@b.c)>>", "", meta.Info{}},
		"empty xmp":                {xmp(""), info, "", meta.Info{Title: "Old Title", SortTitle: "Old Title", People: people("Old Author")}},
		"broken xmp":               {xmp(xmpTitle("New"))[:300], info, "", meta.Info{Title: "Old Title", SortTitle: "Old Title", People: people("Old Author")}},
		"no list around the title": {xmp("<dc:title>Plain</dc:title><dc:creator>Ann</dc:creator>"), "", "", meta.Info{Title: "Plain", SortTitle: "Plain", People: people("Ann")}},
		"several languages":        {xmp(`<dc:title><rdf:Alt><rdf:li xml:lang="de">Eins</rdf:li><rdf:li xml:lang="x-default">Two</rdf:li></rdf:Alt></dc:title>`), "", "", meta.Info{Title: "Two", SortTitle: "Two"}},
		"no default language":      {xmp(`<dc:title><rdf:Alt><rdf:li xml:lang="de">Eins</rdf:li><rdf:li xml:lang="en">Two</rdf:li></rdf:Alt></dc:title>`), "", "", meta.Info{Title: "Eins", SortTitle: "Eins"}},
		"titles of other things":   {xmp(`<pdf:title>Wrong</pdf:title><pdf:x><dc:title>Inside</dc:title></pdf:x>`), "", "", meta.Info{}},
		"language in xmp":          {xmp(xmpTitle("The Trial") + "<dc:language><rdf:Bag><rdf:li>x</rdf:li><rdf:li>DE_at</rdf:li></rdf:Bag></dc:language>"), "", "/Lang (en)", meta.Info{Title: "The Trial", SortTitle: "The Trial", Language: "de-at"}},
		"language in the catalog":  {"", "<</Title (The Trial)>>", "/Lang (en-GB)", meta.Info{Title: "The Trial", SortTitle: "Trial, The", Language: "en-GB"}},
		"two authors in one field": {"", "<</Title (T) /Author (Ann One and Bob Two; Cid)>>", "", meta.Info{Title: "T", SortTitle: "T", People: people("Ann One and Bob Two; Cid")}},
		"numbers in a name":        {"", "<</Tit#6Ce (T) /Auth#6fr (Ann)>>", "", meta.Info{Title: "T", SortTitle: "T", People: people("Ann")}}, "wrong number in a name": {"", "<</Title#6 (T)>>", "", meta.Info{}},
		"title is no text": {"", "<</Title 5 /Author /Ann>>", "", meta.Info{}}, "the list is a list": {"", "[1]", "", meta.Info{}},
	} {
		row.want.Pages = 8
		wantPDF(t, name, textPDF(row.xml, row.info, row.catalog), row.want)
	}

	direct := newPDF().piece(1, "<< /Pages << /Count 8 >> >>").piece(3, "(Far)").end("/Root 1 0 R /Info << /Title 3 0 R >>").String()
	wantPDF(t, "title in another piece", direct, meta.Info{Title: "Far", SortTitle: "Far", Pages: 8})
	changed := newPDF().piece(1, "<< /Pages << /Count 8 >> >>").piece(3, "<</Title (First)>>").end("/Root 1 0 R /Info 3 0 R").piece(4, "<</Title (Second)>>").end("/Root 1 0 R /Info 4 0 R").String()
	wantPDF(t, "changed later", changed, meta.Info{Title: "Second", SortTitle: "Second", Pages: 8})
	// The newest list decides, also when it says less. When the newest change has none, the older one is still there.
	less := newPDF().piece(1, "<< /Pages << /Count 8 >> >>").piece(3, "<</Title (First) /Author (Ann)>>").end("/Root 1 0 R /Info 3 0 R").piece(4, "<</Title (Second)>>").end("/Root 1 0 R /Info 4 0 R").String()
	wantPDF(t, "changed to less", less, meta.Info{Title: "Second", SortTitle: "Second", Pages: 8})
	older := newPDF().piece(1, "<< /Pages << /Count 8 >> >>").piece(3, "<</Title (First)>>").end("/Root 1 0 R /Info 3 0 R").piece(4, "<<>>").end("/Root 1 0 R").String()
	wantPDF(t, "only the older list", older, meta.Info{Title: "First", SortTitle: "First", Pages: 8})
	noPages := newPDF().piece(1, "<< >>").piece(3, "<</Title (Only)>>").end("/Root 1 0 R /Info 3 0 R").String()
	wantPDF(t, "title without pages", noPages, meta.Info{Title: "Only", SortTitle: "Only"})
}

// TestPDFLocked: with a password, all texts of the pieces are scrambled. The XML text may be readable.
func TestPDFLocked(t *testing.T) {
	const info = "<< /Title (\x8a\x12\xf0 odd) /Author (\x01\x02x) >>"
	lock := func(content string) string { return strings.Replace(content, "/Size 10", "/Encrypt 9 0 R", 1) }
	wantPDF(t, "scrambled", lock(textPDF("", info, "/Lang (en)")), meta.Info{Pages: 8})
	wantPDF(t, "scrambled xml", lock(textPDF("\x8a\x12\xf0<\x00>", info, "")), meta.Info{Pages: 8})
	wantPDF(t, "readable xml", lock(textPDF(xmp(xmpTitle("New")), info, "")), meta.Info{Title: "New", SortTitle: "New", Pages: 8})
}

func TestPDFLetters(t *testing.T) {
	for text, want := range map[string]string{
		// The numbers are octal: 0x90, 0x91, 0xA0 and 0x93.
		"(Caf\xe9 \\220q\\221 \\240 \\223)": "Caf\u00e9 \u2019q\u201a \u20ac \ufb01",
		"(\\215x\\216 \\205 \\203)":         "“x” – …", "(a\\030\\037\\222)": "a\u02d8\u02dc\u2122", "(a\\237)": "a\uFFFD", "<4a6F>": "Jo",
		"(\xfe\xff\x00D\x00\xfc\x20\x1c\xd8\x3d\xde\x00)": "Dü“😀", "(\xff\xfeD\x00\xfc\x00)": "Dü", "(\xef\xbb\xbfD\xc3\xbc)": "Dü", "(D\xc3\xbc)": "Dü", "<FEFF0044>": "D", "(\xfe\xff\x00D\x00)": "D\uFFFD",
		"(  two\\n lines\\t )": "two lines", "(a\u202eb)": "ab", "(\xfe\xff)": "",
	} {
		info, err := readPDF(t, textPDF("", "<</Title "+text+">>", ""), bookfile.DefaultLimits())

		if err != nil || info.Title != want {
			t.Errorf("%q = %q, %v, want %q", text, info.Title, err, want)
		}
	}
}

func TestPDFBadTitles(t *testing.T) {
	for _, bad := range []string{
		"Microsoft Word - final3", "MICROSOFT POWERPOINT", "Microsoft Excel - a", "untitled", "Untitled-1", "Untitled 12", "unknown", "Title", "no title", "None", "document", "Document 3", "Document3", "Layout 1", "slide 1", "scan", "Scan0001",
		"Unbenannt", "sans titre", "sin titulo", "Senza titolo", "book.pdf", "Final.DOCX", "x.indd", "C:\\books\\x", "d:\\x", "http://x.org/a", "https://x", "www.x.org", "978014118", "9 78014 118", "12-34-56", "11/22/63", "-", "...", "?!", "", " ",
	} {
		info, err := readPDF(t, textPDF("", "<</Title ("+strings.ReplaceAll(bad, `\`, `\\`)+") /Author (Ann)>>", ""), bookfile.DefaultLimits())

		if err != nil || info.Title != "" || info.SortTitle != "" || len(info.People) != 1 {
			t.Errorf("%q gave the title %q, error %v, want none", bad, info.Title, err)
		}
	}

	for _, good := range []string{
		"1984", "2001", "Catch-22", "Untitled Poems", "The Unknown", "Title Deeds", "Documentary", "Scanner Darkly", "Slides and Ladders", "Microsoft: A History", "Node.js", "A.I.", "Layout", "Dr. No", "M", "7 Habits", "Документ", "Wwwhat", "None of This Is True", "Unknown?", "Mr. Pdf",
	} {
		info, err := readPDF(t, textPDF("", "<</Title <FEFF"+hexUTF16(good)+">>>", ""), bookfile.DefaultLimits())

		// "Layout" alone is on the list of bad words. Everything else here is a book.
		if want := map[bool]string{true: "", false: good}[good == "Layout"]; err != nil || info.Title != want {
			t.Errorf("%q gave the title %q, error %v, want %q", good, info.Title, err, want)
		}
	}

	for name, want := range map[string]bool{
		"unknown": false, "Unknown Author": false, "ADMIN": false, "Administrator": false, "user": false, "owner": false, "root": false, "guest": false, "Windows User": false, "default": false, "Microsoft": false, "n/a": false, "none": false, "author": false,
		"ann@x.org": false, "123": false, "": false, "-": false, "Ann": true, "User One": true, "Root, Ann": true, "Microsoft Press": true, "Anonymous": true, "50 Cent": true, "Лев": true,
	} {
		info, err := readPDF(t, textPDF("", "<</Title (T) /Author <FEFF"+hexUTF16(name)+">>>", ""), bookfile.DefaultLimits())

		if err != nil || (len(info.People) == 1) != want {
			t.Errorf("author %q gave %+v, error %v, want one: %v", name, info.People, err, want)
		}
	}
}

// hexUTF16 writes a text as a PDF program does it for letters outside the old alphabet. All letters here fit into two bytes.
func hexUTF16(text string) string {
	var out strings.Builder

	for _, char := range text {
		fmt.Fprintf(&out, "%04X", char)
	}

	return out.String()
}

func TestPDFTextLimits(t *testing.T) {
	names := make([]string, 300)

	for i := range names {
		names[i] = fmt.Sprintf("Author %d", i)
	}

	info, err := readPDF(t, textPDF(xmp(xmpTitle(strings.Repeat("é", 5000))+xmpAuthors(names...)), "", ""), bookfile.DefaultLimits())
	storeOK(t, err)
	storeWant(t, []int{len([]rune(info.Title)), len(info.People), info.Pages}, []int{1000, 100, 8})
	deep := xmp(strings.Repeat("<a>", 200) + strings.Repeat("</a>", 200) + xmpTitle("New"))
	wantPDF(t, "too deep", textPDF(deep, "<</Title (Old)>>", ""), meta.Info{Title: "Old", SortTitle: "Old", Pages: 8})
	large := xmp(xmpTitle("New") + strings.Repeat(" ", 3<<20))
	wantPDF(t, "xml over 2 MB", textPDF(large, "<</Title (Old)>>", ""), meta.Info{Title: "Old", SortTitle: "Old", Pages: 8})
	damaged := xmp(xmpTitle("New") + "</x>")
	wantPDF(t, "damaged behind the title", textPDF(damaged, "", ""), meta.Info{Title: "New", SortTitle: "New", Pages: 8})

	// The number of pages is known before the long title would need more than may be read.
	limits := bookfile.DefaultLimits()
	limits.Block, limits.Read = 1000, 10_000
	info, err = readPDF(t, textPDF("", "<</Title ("+strings.Repeat("long ", 8000)+")>>", ""), limits)

	if err != nil || info.Title != "" || info.Pages != 8 {
		t.Errorf("a title that needs too much: %q, %d pages, %v, want no title and 8 pages", info.Title, info.Pages, err)
	}

	bomb := strings.Replace(xmp(xmpTitle("a&b;")), "<?xpacket begin", `<!DOCTYPE x [<!ENTITY b "bbbb">]><?xpacket begin`, 1)
	info, err = readPDF(t, textPDF(bomb, "", ""), bookfile.DefaultLimits())

	if err != nil || strings.Contains(info.Title, "bbbb") {
		t.Errorf("an entity of the document was used: %q, %v", info.Title, err)
	}
}

func TestPDFTextStorageFailsAnywhere(t *testing.T) {
	content := textPDF(xmp(xmpTitle("New")+xmpAuthors("Ann")), "<</Title (Old) /Author (Old)>>", "/Lang (en) /X ("+strings.Repeat("x", 3000)+")")
	limits := bookfile.DefaultLimits()
	limits.Block, limits.Blocks = 100, 4
	file := openBook(t, t.Context(), fakeBook(content), limits)
	info, err := meta.PDF(file)
	storeOK(t, err)
	storeWant(t, info.Title, "New")

	for good := range file.Usage().Questions {
		fake := fakeBook(content)
		fake.setSequence("ReadAt", append(make([]fakePlan, good), fakePlan{err: errStorage, remaining: -1})...)
		info, err := meta.PDF(openBook(t, t.Context(), fake, limits))

		if !errors.Is(err, errStorage) || info.Title != "" {
			t.Errorf("after %d good questions: %q, %v, want the error of the storage", good, info.Title, err)
		}
	}
}

// TestReadPDFTitles goes the whole way: a good title, a bad one, and none.
func TestReadPDFTitles(t *testing.T) {
	r := newReadTest(t, testDir(t), format.Ebook, slowDoor())

	for name, info := range map[string]string{"a.pdf": "<</Title (The Calculus) /Author (Silvanus Thompson)>>", "bad one.pdf": "<</Title (Microsoft Word - 1.doc) /Author (Admin)>>", "none.pdf": ""} {
		r.fake.write(name, textPDF("", info, ""), sourceStamp)
	}

	r.list(t)
	report, err := scan.Read(t.Context(), r.c, r.gate, r.covers, nil)
	storeOK(t, err)
	wantRead(t, report, 3, 3, "", "")
	titles, err := r.c.Titles(t.Context(), "memory")
	storeOK(t, err)
	storeWant(t, titles, []store.TitledFile{
		{Title: "bad one", Path: "bad one.pdf", Authors: []string{}, Pages: 8}, {Title: "The Calculus", Path: "a.pdf", Authors: []string{"Silvanus Thompson"}, Pages: 8}, {Title: "none", Path: "none.pdf", Authors: []string{}, Pages: 8},
	})
	storeWant(t, fileAt(t, r.c, "memory", "a.pdf").ReadVersion, 4)
}
