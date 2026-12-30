package tests

import (
	"archive/zip"
	"errors"
	"fmt"
	"math/rand"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"
	"unicode/utf16"

	"github.com/7DedSins/Almagest/server/internal/bookfile"
	"github.com/7DedSins/Almagest/server/internal/meta"
)

const container = `<?xml version="1.0"?><container version="1.0" xmlns="urn:oasis:names:tc:opendocument:xmlns:container"><rootfiles>
	<rootfile full-path="OEBPS/content.opf" media-type="application/oebps-package+xml"/></rootfiles></container>`

// opf puts the elements of metadata into a package document, as it is in real books, with a list of chapters behind it.
func opf(metadata string) string {
	return `<?xml version="1.0" encoding="utf-8"?><package xmlns="http://www.idpf.org/2007/opf" version="3.0" unique-identifier="id"><metadata xmlns:dc="http://purl.org/dc/elements/1.1/" xmlns:opf="http://www.idpf.org/2007/opf">` +
		metadata + `</metadata><manifest><item id="a" href="a.xhtml" media-type="application/xhtml+xml"/></manifest><spine><itemref idref="a"/></spine></package>`
}

// epub builds an EPUB with this package document. A part in extra with a name that is there already replaces it.
func epub(t *testing.T, document string, extra ...zipPart) string {
	t.Helper()
	parts := []zipPart{
		{name: "mimetype", data: "application/epub+zip"},
		{name: "META-INF/container.xml", data: container, method: zip.Deflate},
		{name: "OEBPS/content.opf", data: document, method: zip.Deflate},
		{name: "OEBPS/a.xhtml", data: "<html/>"},
	}

	for _, part := range extra {
		replaced := false

		for i := range parts {
			if parts[i].name == part.name {
				parts[i], replaced = part, true
			}
		}

		if !replaced {
			parts = append(parts, part)
		}
	}

	return makeZip(t, parts...)
}

func readEPUB(t *testing.T, content string, limits bookfile.Limits) (meta.Info, error) {
	t.Helper()

	return meta.EPUB(openBook(t, t.Context(), fakeBook(content), limits))
}

// mustInfo reads the metadata of a book that has no problem.
func mustInfo(t *testing.T, metadata string) meta.Info {
	t.Helper()
	info, err := readEPUB(t, epub(t, opf(metadata)), bookfile.DefaultLimits())

	if err != nil {
		t.Errorf("%.200s\ngave the error %v", metadata, err)
	}

	return info
}

func wantInfo(t *testing.T, metadata string, want meta.Info) {
	t.Helper()

	if got := mustInfo(t, metadata); !reflect.DeepEqual(got, want) {
		t.Errorf("%s\ngot  %+v\nwant %+v", metadata, got, want)
	}
}

func TestEPUBVersion3(t *testing.T) {
	wantInfo(t, `
		<dc:identifier id="id">urn:uuid:A1B0D67E-2E81-4DF5-9E67-A64CBE366809</dc:identifier>
		<dc:identifier id="i2">urn:isbn:978-0-441-17271-9</dc:identifier>
		<dc:title id="t0">Dune Chronicles: Dune</dc:title><meta refines="#t0" property="title-type">expanded</meta>
		<dc:title id="t1">Dune</dc:title><meta refines="#t1" property="title-type">main</meta><meta refines="#t1" property="file-as">Dune (1965)</meta>
		<dc:title id="t2">A Novel</dc:title><meta refines="#t2" property="title-type">subtitle</meta>
		<dc:creator id="c1">Frank Herbert</dc:creator><meta refines="#c1" property="role" scheme="marc:relators">aut</meta><meta refines="#c1" property="file-as">Herbert, Frank</meta>
		<dc:creator id="c2">John Schoenherr</dc:creator><meta refines="#c2" property="role" scheme="marc:relators">ill</meta>
		<dc:contributor id="c3">calibre (7.1)</dc:contributor><meta refines="#c3" property="role">bkp</meta>
		<dc:contributor>Somebody Else</dc:contributor>
		<dc:language>en-US</dc:language><dc:publisher>Ace Books</dc:publisher><dc:date>1965-08-01T00:00:00+00:00</dc:date>
		<dc:subject>Science Fiction</dc:subject><dc:subject>Deserts</dc:subject><dc:subject>science fiction</dc:subject>
		<dc:description>&lt;p&gt;Set on the &lt;i&gt;desert&lt;/i&gt; planet&lt;/p&gt;&lt;p&gt;Arrakis &amp;amp; more&lt;/p&gt;</dc:description>
		<meta property="belongs-to-collection" id="s">Dune</meta><meta refines="#s" property="collection-type">series</meta><meta refines="#s" property="group-position">1</meta>
		<meta property="belongs-to-collection" id="x">Masterworks</meta><meta refines="#x" property="collection-type">set</meta>
		<meta property="dcterms:modified">2020-01-01T00:00:00Z</meta>`,
		meta.Info{
			Title: "Dune", SortTitle: "Dune (1965)", Subtitle: "A Novel", Description: "Set on the desert planet\nArrakis & more",
			Language: "en-US", Publisher: "Ace Books", Published: "1965-08-01",
			Identifiers: map[string]string{"uuid": "a1b0d67e-2e81-4df5-9e67-a64cbe366809", "isbn": "9780441172719"},
			People: []meta.Person{
				{Name: "Frank Herbert", SortName: "Herbert, Frank", Role: "author"}, {Name: "John Schoenherr", Role: "illustrator"}, {Name: "Somebody Else", Role: "contributor"},
			},
			Series: []meta.Series{{Name: "Dune", Number: "1"}}, Subjects: []string{"Science Fiction", "Deserts"},
		})
}

// TestEPUBFirstRefinement: when a book says two things about one element, the first one counts.
func TestEPUBFirstRefinement(t *testing.T) {
	got := mustInfo(t, `<dc:creator id="c">Ann</dc:creator><meta refines="#c" property="role">trl</meta><meta refines="#c" property="role">aut</meta>`)
	storeWant(t, got.People, []meta.Person{{Name: "Ann", Role: "translator"}})
}

func TestEPUBVersion2(t *testing.T) {
	wantInfo(t, `
		<dc:title>The Hobbit</dc:title>
		<dc:creator opf:role="aut" opf:file-as="Tolkien, J. R. R.">J. R. R. Tolkien</dc:creator>
		<dc:creator opf:role="trl">Walter Scherf</dc:creator><dc:creator opf:role="xyz">Odd One</dc:creator>
		<dc:contributor opf:role="nrt">Rob Inglis</dc:contributor><dc:contributor opf:role="edt">Ed Itor</dc:contributor>
		<dc:creator opf:role="aut">J. R. R. Tolkien</dc:creator>
		<dc:date opf:event="modification">2011-05-06</dc:date><dc:date opf:event="publication">1937</dc:date>
		<dc:identifier opf:scheme="ISBN">0-395-07122-4</dc:identifier><dc:identifier opf:scheme="AMAZON">B007978NPG</dc:identifier>
		<dc:identifier opf:scheme="uuid">urn:uuid:ABC</dc:identifier><dc:identifier>just a text</dc:identifier>
		<dc:language>EN_gb</dc:language>
		<meta name="calibre:series" content="Middle-earth"/><meta name="calibre:series_index" content="2.0"/><meta name="cover" content="cover-image"/>`,
		meta.Info{
			Title: "The Hobbit", SortTitle: "Hobbit, The", Language: "en-gb", Published: "1937",
			Identifiers: map[string]string{"isbn": "0395071224", "amazon": "B007978NPG", "uuid": "abc"},
			People: []meta.Person{
				{Name: "J. R. R. Tolkien", SortName: "Tolkien, J. R. R.", Role: "author"}, {Name: "Walter Scherf", Role: "translator"}, {Name: "Odd One", Role: "contributor"},
				{Name: "Rob Inglis", Role: "narrator"}, {Name: "Ed Itor", Role: "editor"},
			},
			Series: []meta.Series{{Name: "Middle-earth", Number: "2"}},
		})
}

// TestEPUBOldBook has the extra level and the capital letters of books from before 2007.
func TestEPUBOldBook(t *testing.T) {
	document := `<?xml version="1.0"?><!DOCTYPE package PUBLIC "+//ISBN 0-9673008-1-9//DTD OEB 1.2 Package//EN" "http://openebook.org/dtds/oeb-1.2/oebpkg12.dtd">
		<package unique-identifier="x"><metadata><dc-metadata xmlns:dc="http://purl.org/dc/elements/1.1/"><dc:Title>Emma</dc:Title><dc:Creator role="aut">Jane Austen</dc:Creator>
		<dc:Language>en</dc:Language></dc-metadata><x-metadata><meta name="calibre:series" content="Old"/></x-metadata></metadata></package>`
	got, err := readEPUB(t, epub(t, document), bookfile.DefaultLimits())
	storeOK(t, err)
	storeWant(t, got, meta.Info{
		Title: "Emma", SortTitle: "Emma", Language: "en", People: []meta.Person{{Name: "Jane Austen", Role: "author"}}, Series: []meta.Series{{Name: "Old"}},
	})
}

func TestEPUBTitles(t *testing.T) {
	const main, sub = `<meta refines="#%s" property="title-type">main</meta>`, `<meta refines="#%s" property="title-type">subtitle</meta>`

	for metadata, want := range map[string][3]string{
		"": {},
		"<dc:title>  A\n\tLong   Title </dc:title>":                                                      {"A Long Title", "Long Title, A", ""},
		"<dc:title> </dc:title><dc:title>Second</dc:title>":                                              {"Second", "Second", ""},
		"<dc:title>First</dc:title><dc:title>Second</dc:title>":                                          {"First", "First", ""},
		`<dc:title id="s">Sub</dc:title>` + fmt.Sprintf(sub, "s") + "<dc:title>B</dc:title>":             {"B", "B", "Sub"},
		`<dc:title id="s">Only</dc:title>` + fmt.Sprintf(sub, "s"):                                       {"Only", "Only", "Only"},
		`<dc:title>A1</dc:title><dc:title id="m">Main</dc:title>` + fmt.Sprintf(main, "m"):               {"Main", "Main", ""},
		`<dc:title>The Trial</dc:title><dc:language>de</dc:language>`:                                    {"The Trial", "The Trial", ""},
		`<dc:title>the trial</dc:title><dc:language>en-GB</dc:language>`:                                 {"the trial", "trial, the", ""},
		`<dc:title>The</dc:title>`:                                                                       {"The", "The", ""},
		`<dc:title>Theory</dc:title>`:                                                                    {"Theory", "Theory", ""},
		`<dc:title>An Eye</dc:title>`:                                                                    {"An Eye", "Eye, An", ""},
		`<dc:title>The B</dc:title><meta name="calibre:title_sort" content="Sorted"/>`:                   {"The B", "Sorted", ""},
		`<dc:title opf:file-as="Bee">The B</dc:title><meta name="calibre:title_sort" content="Sorted"/>`: {"The B", "Bee", ""},
		`<dc:title>Tom &amp; Jerry&nbsp;&eacute;&#233;</dc:title>`:                                       {"Tom & Jerry éé", "Tom & Jerry éé", ""},
		`<dc:title>Tom & Jerry</dc:title>`:                                                               {"Tom & Jerry", "Tom & Jerry", ""},
		"<dc:title>So\u00adft\u200b \u202eevil \u200cok\x07!</dc:title>":                                 {"Soft evil \u200cok !", "Soft evil \u200cok !", ""},
		"<dc:title>bad \xff byte</dc:title>":                                                             {"bad \uFFFD byte", "bad \uFFFD byte", ""},
		"<dc:title><span>In</span>side</dc:title>":                                                       {"Inside", "Inside", ""},
		// U+009B is a hidden control sign. Some terminals take it as the start of a command, like "\x1b[".
		"<dc:title>x&#x9b;2Jb\u007fc</dc:title>": {"x 2Jb c", "x 2Jb c", ""},
		`<dc:title id="e">Dune Chronicles: Dune</dc:title><meta refines="#e" property="title-type">expanded</meta><dc:title>Dune</dc:title>`: {"Dune", "Dune", ""},
		"<dc:title><![CDATA[<Raw>]]></dc:title>": {"<Raw>", "<Raw>", ""},
	} {
		got := mustInfo(t, metadata)

		if have := [3]string{got.Title, got.SortTitle, got.Subtitle}; have != want {
			t.Errorf("%q\ngot  %q\nwant %q", metadata, have, want)
		}
	}
}

func TestEPUBSmallFields(t *testing.T) {
	for metadata, want := range map[string]string{
		`<dc:language>xx yy</dc:language><dc:language>DE-de</dc:language>`: "de-de|||", `<dc:language>und</dc:language>`: "|||", `<dc:language>UND</dc:language>`: "|||",
		`<dc:language>english</dc:language>`: "|||", `<dc:language>pt_BR</dc:language>`: "pt-BR|||",
		`<dc:date>0101-01-01T00:00:00+00:00</dc:date>`: "|||", `<dc:date>1999-07</dc:date>`: "|1999-07||", `<dc:date>May 1999</dc:date>`: "|||",
		`<dc:date opf:event="creation">2001</dc:date>`: "|||", `<dc:date opf:event="creation">2001</dc:date><dc:date>1980</dc:date>`: "|1980||",
		`<dc:date>19991</dc:date>`: "|1999||", `<dc:date>  1955-01-02 </dc:date>`: "|1955-01-02||",
		`<dc:publisher> </dc:publisher><dc:publisher>Ace&#10;Books</dc:publisher>`:                                                     "||Ace Books|",
		`<dc:description>a &lt; b and c &gt; d</dc:description>`:                                                                       "|||a < b and c > d",
		`<dc:description>&lt;style&gt;p {x: y}&lt;/style&gt;One&lt;br/&gt;Two&lt;div&gt; &lt;/div&gt;&lt;li&gt;Three</dc:description>`: "|||One/Two/Three",
		`<dc:description>&lt;SCRIPT&gt;alert(1)&lt;/script &gt;ok &lt;a href="x"&gt;link&lt;/a&gt;</dc:description>`:                   "|||ok link",
		`<dc:description>One<p>Two</p></dc:description>`:                                                                               "|||One/Two", `<dc:description>&lt;p&gt;The tag &amp;lt;b&amp;gt; is bold&lt;/p&gt;</dc:description>`: "|||The tag <b> is bold",
		`<dc:description><p>One</p><p>Two</p></dc:description>`:           "|||One/Two",
		`<dc:description>Fish &amp;amp; Chips &amp;lt;3</dc:description>`: "|||Fish & Chips <3",
		`<dc:description>open &lt;b</dc:description>`:                     "|||open <b",
		"<dc:description>one\n\n\n  two   words</dc:description>":         "|||one/two words",
	} {
		got := mustInfo(t, metadata)

		if have := strings.Join([]string{got.Language, got.Published, got.Publisher, strings.ReplaceAll(got.Description, "\n", "/")}, "|"); have != want {
			t.Errorf("%s\ngot  %q\nwant %q", metadata, have, want)
		}
	}
}

func TestEPUBIdentifiers(t *testing.T) {
	for metadata, want := range map[string]map[string]string{
		`<dc:identifier>9780441172719</dc:identifier>`: {"isbn": "9780441172719"}, `<dc:identifier>isbn:0-8044-2957-X</dc:identifier>`: {"isbn": "080442957X"},
		`<dc:identifier opf:scheme="isbn">080442957x</dc:identifier>`: {"isbn": "080442957X"}, `<dc:identifier>URN:ISBN:979 10 90636 07 1</dc:identifier>`: {"isbn": "9791090636071"},
		// One digit is wrong, X stands in the middle, or the number is no ISBN at all. A bare ISBN-10 may be any number of a shop.
		`<dc:identifier opf:scheme="ISBN">9780441172718</dc:identifier>`: nil, `<dc:identifier opf:scheme="ISBN">08044295X7</dc:identifier>`: nil,
		`<dc:identifier opf:scheme="ISBN">0395071225</dc:identifier>`: nil, `<dc:identifier opf:scheme="ISBN">0X00000009</dc:identifier>`: nil,
		`<dc:identifier>4006381333931</dc:identifier>`: nil, `<dc:identifier>0395071224</dc:identifier>`: nil, `<dc:identifier opf:scheme="ISBN">4006381333931</dc:identifier>`: nil,
		`<dc:identifier opf:scheme="ISBN">bad</dc:identifier><dc:identifier opf:scheme="ISBN">9780441172719</dc:identifier><dc:identifier opf:scheme="ISBN">0395071224</dc:identifier>`: {"isbn": "9780441172719"},
		`<dc:identifier opf:scheme="DOI">10.1000/182</dc:identifier><dc:identifier opf:scheme="doi">second</dc:identifier>`:                                                             {"doi": "10.1000/182"},
		`<dc:identifier>http://www.gutenberg.org/11</dc:identifier><dc:identifier>https://second</dc:identifier>`:                                                                       {"uri": "http://www.gutenberg.org/11"},
		`<dc:identifier opf:scheme="two words">x</dc:identifier><dc:identifier opf:scheme="URI"> </dc:identifier>`:                                                                      nil,
	} {
		if got := mustInfo(t, metadata).Identifiers; !reflect.DeepEqual(got, want) {
			t.Errorf("%s\ngot  %v\nwant %v", metadata, got, want)
		}
	}
}

func TestEPUBSeries(t *testing.T) {
	collection := func(id, name, kind, number string) string {
		text := fmt.Sprintf(`<meta property="belongs-to-collection" id="%s">%s</meta>`, id, name)

		if kind != "" {
			text += fmt.Sprintf(`<meta refines="#%s" property="collection-type">%s</meta>`, id, kind)
		}

		if number != "" {
			text += fmt.Sprintf(`<meta refines="#%s" property="group-position">%s</meta>`, id, number)
		}

		return text
	}

	for metadata, want := range map[string][]meta.Series{
		collection("a", "One", "", "1.5") + collection("b", "Two", "series", "x") + collection("c", "Set", "set", "3"):                   {{Name: "One", Number: "1.5"}, {Name: "Two"}},
		collection("a", "One", "", "3") + `<meta name="calibre:series" content="One"/><meta name="calibre:series_index" content="3.0"/>`: {{Name: "One", Number: "3"}},
		`<meta name="calibre:series" content="A"/><meta name="calibre:series_index" content="0"/>`:                                       {{Name: "A", Number: "0"}},
		`<meta name="calibre:series" content="A"/><meta name="calibre:series_index" content="-1"/>`:                                      {{Name: "A"}},
		`<meta name="calibre:series" content="A"/><meta name="calibre:series_index" content="10.50"/>`:                                   {{Name: "A", Number: "10.5"}},
		`<meta name="calibre:series" content=" "/><meta name="calibre:series_index" content="1"/>`:                                       nil,
	} {
		if got := mustInfo(t, metadata).Series; !reflect.DeepEqual(got, want) {
			t.Errorf("%s\ngot  %+v\nwant %+v", metadata, got, want)
		}
	}
}

// TestEPUBLetters has the same title in the letters of different times and countries.
func TestEPUBLetters(t *testing.T) {
	document := func(encoding, title string) string {
		return `<?xml version="1.0" encoding="` + encoding + `"?><package><metadata><title>` + title + `</title></metadata></package>`
	}

	wide := func(text string, big, mark bool) string {
		var out []byte

		if mark {
			text = "\ufeff" + text
		}

		for _, unit := range utf16.Encode([]rune(text)) {
			if big {
				out = append(out, byte(unit>>8), byte(unit))
			} else {
				out = append(out, byte(unit), byte(unit>>8))
			}
		}

		return string(out)
	}

	for name, text := range map[string]string{
		"utf-8": document("UTF-8", "Café “x” 😀"), "utf-8 with a mark": "\ufeff" + document("utf-8", "Café “x” 😀"),
		"utf-16 little": wide(document("utf-16", "Café “x” 😀"), false, true), "utf-16 big": wide(document("UTF-16", "Café “x” 😀"), true, true),
		"utf-16 little, no mark": wide(document("utf-16", "Café “x” 😀"), false, false), "utf-16 big, no mark": wide(document("utf-16", "Café “x” 😀"), true, false),
		"windows": document("Windows-1252", "Caf\xe9 \x93x\x94 &#128512;"), "latin": document("ISO-8859-1", "Caf\xe9 \x93x\x94 &#x1F600;"),
		"no declaration": strings.SplitAfterN(document("x", "Café “x” 😀"), "?>", 2)[1], "version 1.1": strings.Replace(document("utf-8", "Café “x” 😀"), "1.0", "1.1", 1),
		"single quotes": strings.ReplaceAll(document("windows-1252", "Caf\xe9 \x93x\x94 😀"), `"`, "'"),
	} {
		got, err := readEPUB(t, epub(t, text), bookfile.DefaultLimits())
		want := "Café “x” 😀"

		if name == "single quotes" {
			// The four bytes of the picture are four letters in this old alphabet.
			want = "Café “x” ðŸ˜€"
		}

		if err != nil || got.Title != want {
			t.Errorf("%s: title %q, error %v, want %q", name, got.Title, err, want)
		}
	}

	_, err := readEPUB(t, epub(t, document("gb2312", "x")), bookfile.DefaultLimits())
	wantBookError(t, err, bookfile.ErrBroken)

	if err == nil || !strings.Contains(err.Error(), `"gb2312"`) {
		t.Errorf("the error %v does not name the letters", err)
	}
}

// TestEPUBFindsDocument has books whose signpost is missing, damaged or wrong.
func TestEPUBFindsDocument(t *testing.T) {
	good := opf("<dc:title>Found</dc:title>")
	pointing := func(to string) zipPart {
		return zipPart{name: "META-INF/container.xml", data: strings.Replace(container, "OEBPS/content.opf", to, 1)}
	}

	for name, row := range map[string]struct {
		parts []zipPart
		want  bool
	}{
		"right":                      {[]zipPart{{name: "META-INF/container.xml", data: container}, {name: "OEBPS/content.opf", data: good}}, true},
		"no signpost":                {[]zipPart{{name: "book.OPF", data: good}}, true},
		"no signpost, two documents": {[]zipPart{{name: "a.opf", data: good}, {name: "b.opf", data: good}}, false},
		"broken signpost":            {[]zipPart{{name: "META-INF/container.xml", data: "<container><"}, {name: "x/y.opf", data: good}}, true},
		"signpost to nothing":        {[]zipPart{pointing("gone.opf"), {name: "y.opf", data: good}}, true},
		"signpost to outside":        {[]zipPart{pointing("../../etc/passwd")}, false},
		"signpost to itself":         {[]zipPart{pointing("META-INF/container.xml")}, false},
		"other capital letters":      {[]zipPart{pointing("oebps/Content.opf"), {name: "OEBPS/content.OPF", data: good}, {name: "z.opf", data: "<a/>"}}, true},
		"capitals fit twice":         {[]zipPart{pointing("oebps/Content.opf"), {name: "OEBPS/content.OPF", data: good}, {name: "OEBPS/CONTENT.opf", data: good}}, false},
		"signpost in small letters":  {[]zipPart{{name: "meta-inf/container.xml", data: container}, {name: "OEBPS/content.opf", data: good}, {name: "z.opf", data: "<a/>"}}, true},
		"written like a web address": {[]zipPart{pointing("my%20book.opf"), {name: "my book.opf", data: good}, {name: "z.opf", data: "<a/>"}}, true},
		"a real percent sign":        {[]zipPart{pointing("100%25.opf"), {name: "100%25.opf", data: good}, {name: "100%.opf", data: "<a/>"}}, true},
		"other kind first": {[]zipPart{{name: "META-INF/container.xml", data: `<container><rootfiles><rootfile full-path="a.pdf" media-type="application/pdf"/><rootfile full-path="b.opf"/></rootfiles></container>`},
			{name: "a.pdf", data: "%PDF"}, {name: "b.opf", data: good}, {name: "z.opf", data: "<a/>"}}, true},
		"a word document": {[]zipPart{{name: "word/document.xml", data: "<w/>"}}, false},
	} {
		info, err := readEPUB(t, makeZip(t, row.parts...), bookfile.DefaultLimits())

		if row.want && (err != nil || info.Title != "Found") {
			t.Errorf("%s: %q, %v, want the title", name, info.Title, err)
		}

		if !row.want && (info.Title != "" || err == nil) {
			t.Errorf("%s: %q, %v, want no title and an error", name, info.Title, err)
		}

		if err != nil {
			wantBookError(t, err, bookfile.ErrBroken)
		}
	}
}

func TestEPUBDamagedDocument(t *testing.T) {
	broken := func(metadata string) string {
		return strings.SplitAfter(opf(metadata), metadata)[0]
	}
	// The text ends in the middle, but the title was there already.
	info, err := readEPUB(t, epub(t, broken("<dc:title>Kept</dc:title><dc:creator>Ann</dc:creator><dc:desc")), bookfile.DefaultLimits())

	if err != nil || info.Title != "Kept" || len(info.People) != 1 {
		t.Errorf("a cut document = %+v, %v, want the title and no error", info, err)
	}

	info, err = readEPUB(t, epub(t, broken("<dc:creator>Ann</dc:creator><dc:tit")), bookfile.DefaultLimits())
	wantBookError(t, err, bookfile.ErrBroken)
	storeWant(t, info.Title, "")
	// The part itself is damaged. The ZIP reader says so, and the signpost was right, so nothing else is tried.
	_, err = readEPUB(t, epub(t, "", zipPart{name: "OEBPS/content.opf", data: "text", change: func(h *zip.FileHeader) { h.CRC32++ }}), bookfile.DefaultLimits())
	wantBookError(t, err, bookfile.ErrBroken)
	_, err = readEPUB(t, goodStart+" made up", bookfile.DefaultLimits())
	wantBookError(t, err, bookfile.ErrBroken)

	// Neither a missing metadata element nor one at a wrong place is a reason to refuse a book.
	for _, document := range []string{"<package><manifest/></package>", "<package><spine><metadata><title>No</title></metadata></spine></package>"} {
		info, err := readEPUB(t, epub(t, document), bookfile.DefaultLimits())

		if err != nil || !reflect.DeepEqual(info, meta.Info{}) {
			t.Errorf("%s = %+v, %v, want nothing and no error", document, info, err)
		}
	}

	// These have no list of chapters either, so nobody can open them.
	for _, document := range []string{"", " \n", "<other><metadata><title>No</title></metadata></other>", "just text"} {
		info, err := readEPUB(t, epub(t, document), bookfile.DefaultLimits())
		wantBookError(t, err, bookfile.ErrBroken)
		storeWant(t, info.Title, "")
	}
}

func TestEPUBProtected(t *testing.T) {
	encryption := func(algorithms ...string) zipPart {
		text := `<encryption xmlns="urn:oasis:names:tc:opendocument:xmlns:container" xmlns:enc="http://www.w3.org/2001/04/xmlenc#">`

		for _, algorithm := range algorithms {
			text += `<enc:EncryptedData><enc:EncryptionMethod Algorithm="` + algorithm + `"/><enc:CipherData/></enc:EncryptedData>`
		}

		return zipPart{name: "META-INF/encryption.xml", data: text + "</encryption>"}
	}

	const idpf, adobe, aes = "http://www.idpf.org/2008/embedding", "http://ns.adobe.com/pdf/enc#RC", "http://www.w3.org/2001/04/xmlenc#aes128-cbc"

	for name, row := range map[string]struct {
		part      zipPart
		protected bool
	}{
		"scrambled fonts": {encryption(idpf, adobe, idpf), false}, "nothing encrypted": {encryption(), false}, "chapters": {encryption(aes), true},
		"fonts and chapters": {encryption(idpf, aes), true}, "no name": {encryption(""), true}, "apple": {zipPart{name: "META-INF/sinf.xml", data: "x"}, true},
	} {
		info, err := readEPUB(t, epub(t, opf("<dc:title>Dune</dc:title>"), row.part), bookfile.DefaultLimits())
		storeWant(t, info.Title, "Dune")

		if !row.protected {
			storeOK(t, err)
			continue
		}

		wantBookError(t, err, bookfile.ErrProtected)

		if fmt.Sprint(err) != "protected: only an app of the shop can open it" {
			t.Errorf("%s: the reason is %q", name, err)
		}
	}

	info, err := readEPUB(t, epub(t, opf("<dc:title>Dune</dc:title>"), zipPart{name: "META-INF/encryption.xml", data: "<encryption><"}), bookfile.DefaultLimits())
	storeWant(t, info.Title, "Dune")
	wantBookError(t, err, bookfile.ErrBroken)
}

// TestEPUBHostile has books that were made to do harm.
func TestEPUBHostile(t *testing.T) {
	bomb := `<?xml version="1.0"?><!DOCTYPE p [<!ENTITY a "aaaaaaaaaa"><!ENTITY b "&a;&a;&a;&a;&a;&a;&a;&a;"><!ENTITY f SYSTEM "file:///etc/passwd">]><package><metadata><title>x&b;&f;</title></metadata></package>`
	info, err := readEPUB(t, epub(t, bomb), bookfile.DefaultLimits())

	if err != nil || strings.Contains(info.Title, "aaa") || strings.Contains(info.Title, "root:") || !strings.HasPrefix(info.Title, "x") {
		t.Errorf("entities = %q, %v, want them as they are written", info.Title, err)
	}

	limits := bookfile.DefaultLimits()
	deep := func(count int) string {
		return opf("<dc:title>T</dc:title>" + strings.Repeat("<x>", count) + strings.Repeat("</x>", count))
	}
	// package and metadata are two of the 100 open tags.
	_, err = readEPUB(t, epub(t, deep(98)), limits)
	storeOK(t, err)

	// The list of chapters behind the metadata is not read, however long it is.
	long := strings.Replace(opf("<dc:title>T</dc:title>"), "<manifest>", "<manifest>"+strings.Repeat("<i/>", 60_000), 1)
	info, err = readEPUB(t, epub(t, "", zipPart{name: "OEBPS/content.opf", data: long}), limits)
	storeOK(t, err)
	storeWant(t, info.Title, "T")

	for name, document := range map[string]string{
		"101 open tags":       deep(99),
		"100,000 small tags":  opf("<dc:title>T</dc:title>" + strings.Repeat("<x/>", 50_001)),
		"a text over 2 MB":    opf("<dc:title>T</dc:title><x>" + strings.Repeat("ab", 1<<20) + "</x>"),
		"half a million tags": strings.Repeat("<a>", 500_000),
	} {
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		start := time.Now()
		_, err := readEPUB(t, epub(t, document), limits)
		runtime.ReadMemStats(&after)

		if !errors.Is(err, bookfile.ErrLimit) {
			t.Errorf("%s: %v, want ErrLimit", name, err)
		}

		if used, took := (after.TotalAlloc-before.TotalAlloc)>>20, time.Since(start); used > 100 || took > 5*time.Second {
			t.Errorf("%s: %d MB of memory in %v", name, used, took)
		}
	}

	// Everything that can repeat is cut off, and long texts are too.
	many := strings.Repeat("<dc:title>T</dc:title><dc:creator>P%d</dc:creator><dc:subject>S%d</dc:subject><dc:identifier opf:scheme=\"k%d\">v</dc:identifier>", 300)

	for i := range 300 {
		many = strings.Replace(strings.Replace(strings.Replace(many, "%d", fmt.Sprint(i), 1), "%d", fmt.Sprint(i), 1), "%d", fmt.Sprint(i), 1)
	}

	got := mustInfo(t, many)
	storeWant(t, []int{len(got.People), len(got.Subjects), len(got.Identifiers)}, []int{100, 100, 100})
	got = mustInfo(t, "<dc:title>"+strings.Repeat("é ", 1000)+"</dc:title><dc:description>"+strings.Repeat("ü", 30_000)+"</dc:description>")
	storeWant(t, []int{len([]rune(got.Title)), len([]rune(got.Description))}, []int{999, 20_000})

	// A description with a million "<" must not take a million times as long.
	start := time.Now()

	for _, text := range []string{strings.Repeat("&lt;a", 200_000), strings.Repeat("&lt;script&gt;", 100_000), "&lt;script&gt;" + strings.Repeat("&lt;/", 200_000) + "&gt;"} {
		// Not compressed, because such a text would already be too much for the ZIP reader.
		document := zipPart{name: "OEBPS/content.opf", data: opf("<dc:description>" + text + "</dc:description>")}
		_, err := readEPUB(t, epub(t, "", document), limits)
		storeOK(t, err)
	}

	if took := time.Since(start); took > 5*time.Second {
		t.Errorf("three hostile descriptions took %v", took)
	}
}

// TestEPUBDamagedAnywhere changes every byte once. Nothing but a BookError may come out.
func TestEPUBDamagedAnywhere(t *testing.T) {
	whole := epub(t, opf(`<dc:title id="a">Dune</dc:title><meta refines="#a" property="file-as">D</meta><dc:date>1965</dc:date>`), zipPart{name: "META-INF/encryption.xml", data: "<encryption/>"})
	random := rand.New(rand.NewSource(1))
	broken := 0

	for i := range len(whole) {
		damaged := []byte(whole)
		damaged[i] ^= byte(1 + random.Intn(255))
		file := openBook(t, t.Context(), fakeBook(string(damaged)), bookfile.DefaultLimits())
		_, err := meta.EPUB(file)
		file.Close()
		var bookError *bookfile.BookError

		if err != nil && !errors.As(err, &bookError) {
			t.Errorf("byte %d changed: %v is not a BookError", i, err)
		}

		if err != nil {
			broken++
		}
	}

	if broken < 100 {
		t.Errorf("only %d of %d changes were noticed, so this test looks at too little", broken, len(whole))
	}

	// The same with the plain XML text, so that the checksum of the ZIP does not catch everything.
	document := opf(`<dc:title id="a">Dune</dc:title><meta refines="#a" property="title-type">main</meta><dc:identifier>urn:isbn:9780441172719</dc:identifier>`)

	for i := range len(document) {
		damaged := []byte(document)
		damaged[i] = byte(random.Intn(256))
		_, err := readEPUB(t, epub(t, string(damaged)), bookfile.DefaultLimits())
		var bookError *bookfile.BookError

		if err != nil && !errors.As(err, &bookError) {
			t.Errorf("byte %d of the document changed: %v is not a BookError", i, err)
		}
	}
}

// bigEPUB is a book of about 2 MB, as people have it: the package document stands between the chapters and the pictures.
func bigEPUB(t *testing.T) string {
	t.Helper()
	random := rand.New(rand.NewSource(1))
	bytesOf := func(count int) string {
		data := make([]byte, count)
		random.Read(data)

		return string(data)
	}

	parts := []zipPart{{name: "mimetype", data: "application/epub+zip"}, {name: "META-INF/container.xml", data: container}, {name: "chapters", data: bytesOf(900_000)}}
	parts = append(parts, zipPart{name: "OEBPS/content.opf", data: opf("<dc:title>Large</dc:title>"), method: zip.Deflate}, zipPart{name: "pictures", data: bytesOf(1_100_000)})

	return makeZip(t, append(parts, zipPart{name: "META-INF/encryption.xml", data: "<encryption/>"})...)
}

// TestEPUBStorageFailsAnywhere lets the storage fail at every single question. The book is never blamed, and no second way is tried.
func TestEPUBStorageFailsAnywhere(t *testing.T) {
	content := bigEPUB(t)
	limits := bookfile.DefaultLimits()
	limits.Block = 100
	limits.Blocks = 4
	limits.Read = 1 << 30
	file := openBook(t, t.Context(), fakeBook(content), limits)
	info, err := meta.EPUB(file)
	storeOK(t, err)
	storeWant(t, info.Title, "Large")
	questions := file.Usage().Questions

	if questions < 15 {
		t.Fatalf("only %d questions, so this test looks at too little", questions)
	}

	for good := range questions {
		fake := fakeBook(content)
		fake.setSequence("ReadAt", append(make([]fakePlan, good), fakePlan{err: errStorage, remaining: -1})...)
		file := openBook(t, t.Context(), fake, limits)
		info, err := meta.EPUB(file)
		wantNoBlame(t, err, errStorage)

		if asked := file.Usage().Questions; asked != good+1 {
			t.Errorf("after the error at question %d, %d were asked", good+1, asked)
		}

		_ = info
	}
}

func TestZipFind(t *testing.T) {
	_, z := mustZip(t, makeZip(t, zipPart{name: "A/b.txt"}, zipPart{name: "x"}, zipPart{name: "X"}, zipPart{name: "É"}), bookfile.DefaultLimits())

	for name, want := range map[string]string{"A/b.txt": "A/b.txt", "a/B.TXT": "A/b.txt", "x": "x", "X": "X", "é": "É", "b.txt": "", "": ""} {
		if got, ok := z.Find(name); got != want || ok != (want != "") {
			t.Errorf("Find(%q) = %q, %v, want %q", name, got, ok, want)
		}
	}

	_, z = mustZip(t, makeZip(t, zipPart{name: "ab"}, zipPart{name: "AB"}), bookfile.DefaultLimits())

	if got, ok := z.Find("Ab"); ok || got != "" {
		t.Errorf("Find with two answers = %q, %v, want none", got, ok)
	}
}
