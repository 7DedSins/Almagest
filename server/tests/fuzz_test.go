package tests

import (
	"archive/zip"
	"errors"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/7DedSins/Almagest/server/internal/bookfile"
	"github.com/7DedSins/Almagest/server/internal/cover"
	"github.com/7DedSins/Almagest/server/internal/meta"
)

// These tests invent broken files. "go test" only tries the examples given with f.Add. With -fuzz, Go changes them again and again, and keeps every change that
// reaches a new place in the code:
//
//	go test ./tests -run '^$' -fuzz FuzzPDF -fuzztime 2m
//
// When it finds a file that breaks a rule, it saves it in testdata/fuzz, and from then on every "go test" tries that file too.

// fuzzLimits are small, so that a hostile file cannot make the search itself slow.
func fuzzLimits() bookfile.Limits {
	limits := bookfile.DefaultLimits()
	limits.Read, limits.Unpacked, limits.Part, limits.XML = 8<<20, 16<<20, 4<<20, 1<<20
	limits.Picture, limits.Pixels = 1<<20, 1_000_000
	return limits
}

// checkInfo has the rules that hold for every file, good or bad: an answer in short time, only errors that blame the book, and clean texts.
func checkInfo(t *testing.T, start time.Time, info meta.Info, err error) {
	t.Helper()
	var bad *bookfile.BookError

	if err != nil && !errors.As(err, &bad) {
		t.Errorf("the error %v does not blame the book, but the storage never failed", err)
	}

	if passed := time.Since(start); passed > 10*time.Second {
		t.Errorf("it took %v", passed)
	}

	texts := []string{info.Title, info.SortTitle, info.Subtitle, info.Language, info.Publisher, info.Published}

	for _, person := range info.People {
		texts = append(texts, person.Name, person.SortName)

		if person.Name == "" {
			t.Error("a person without a name")
		}
	}

	for _, series := range info.Series {
		texts = append(texts, series.Name, series.Number)
	}

	for kind, value := range info.Identifiers {
		texts = append(texts, kind, value)
	}

	texts = append(texts, info.Subjects...)

	for _, text := range texts {
		if !utf8.ValidString(text) || utf8.RuneCountInString(text) > 1000 || strings.ContainsFunc(text, func(r rune) bool { return r < ' ' || r == 0x7f || r == '\u202e' }) {
			t.Errorf("%q is no clean line", text)
		}
	}

	if !utf8.ValidString(info.Description) || utf8.RuneCountInString(info.Description) > 20_000 {
		t.Errorf("a description of %d bytes", len(info.Description))
	}

	if (info.Title == "") != (info.SortTitle == "") || info.Pages < 0 || info.Pages > 100_000 || len(info.People) > 200 {
		t.Errorf("title %q, sort title %q, %d pages, %d people", info.Title, info.SortTitle, info.Pages, len(info.People))
	}
}

func FuzzPDF(f *testing.F) {
	for _, example := range []string{
		pagesPDF("8"), modernPDF{}.String(), "rubbish" + modernPDF{}.String(), "%PDF-1.7",
		textPDF(xmp(xmpTitle("The New")+xmpAuthors("Ann")), "<< /Title (Old \\220) /Author <FEFF00410042> >>", "/Lang (en)"),
		textPDF("", "<< /Title (A (b) c\\\n) /X [1 2 0 R /N#41 null true] >>", ""),
	} {
		f.Add([]byte(example))
	}

	f.Fuzz(func(t *testing.T, data []byte) {
		start := time.Now()
		info, err := readPDF(t, string(data), fuzzLimits())

		if err != nil {
			t.Errorf("a PDF gave the error %v", err)
		}

		checkInfo(t, start, info, err)
	})
}

// FuzzEPUB changes the texts inside a book. Changing the ZIP around them would nearly always end at a wrong checksum.
func FuzzEPUB(f *testing.F) {
	metadata := `<dc:title id="t">The Hobbit</dc:title><dc:creator opf:role="aut" opf:file-as="Tolkien">J. R. R. Tolkien</dc:creator><meta refines="#t" property="title-type">main</meta>
		<dc:language>en_GB</dc:language><dc:date>1937-09-21</dc:date><dc:identifier>urn:isbn:978-0-441-17271-9</dc:identifier><dc:description>&lt;p&gt;One&lt;/p&gt;</dc:description>
		<meta name="calibre:series" content="Earth"/><meta name="calibre:series_index" content="1.50"/><dc:subject>x</dc:subject>`
	f.Add([]byte(opf(metadata)), []byte(container), []byte("<encryption/>"), []byte(page(`<img src="b.png"/>`)))
	f.Add([]byte(coverOPF(`<meta name="cover" content="c"/>`, item("c", "c%20d.xhtml", "application/xhtml+xml", `properties="cover-image"`), `<guide><reference type="cover" href="c d.xhtml#x"/></guide>`)),
		[]byte(container), []byte(`<encryption><EncryptionMethod Algorithm="http://www.idpf.org/2008/embedding"/></encryption>`), []byte(page(`<svg><image xlink:href="b.png"/></svg>`)))
	f.Add([]byte("\xff\xfe<\x00a\x00/\x00>\x00"), []byte("<container/>"), []byte(""), []byte(`<!DOCTYPE x [<!ENTITY a "b">]><x>&a;</x>`))
	f.Fuzz(func(t *testing.T, document, signpost, locks, around []byte) {
		content := epub(t, string(document), zipPart{name: "META-INF/container.xml", data: string(signpost)}, zipPart{name: "META-INF/encryption.xml", data: string(locks)},
			zipPart{name: "OEBPS/c d.xhtml", data: string(around), method: zip.Deflate}, zipPart{name: "OEBPS/b.png", data: pictureB})
		start := time.Now()
		info, err := readEPUB(t, content, fuzzLimits())
		checkInfo(t, start, info, err)

		if info.Cover != nil && string(info.Cover) != pictureB && !bookfile.IsPicture(info.Cover) {
			t.Errorf("the cover %.20q is no picture", info.Cover)
		}
	})
}

// FuzzZip changes the archive itself.
func FuzzZip(f *testing.F) {
	f.Add([]byte(goodBook))
	f.Fuzz(func(t *testing.T, data []byte) {
		start := time.Now()
		info, err := readEPUB(t, string(data), fuzzLimits())
		checkInfo(t, start, info, err)
	})
}

func FuzzPicture(f *testing.F) {
	picture := sunset(24, 36)
	t := new(testing.T)

	for _, example := range [][]byte{asPNG(t, picture), asJPEG(t, picture), asGIF(t, picture), fromBase64(t, webpLossy), fromBase64(t, webpLossless), layeredJPEG(64, 2)} {
		f.Add(example)
	}

	f.Fuzz(func(t *testing.T, data []byte) {
		folder, limits := coverFolder(t), fuzzLimits()
		limits.PictureTime = 5 * time.Second
		start := time.Now()
		saved, err := folder.Save(t.Context(), data, limits)

		if err != nil && !errors.Is(err, cover.ErrPicture) || (err == nil) != (saved.Key != "") {
			t.Errorf("got %+v, %v", saved, err)
		}

		if passed := time.Since(start); passed > 10*time.Second {
			t.Errorf("it took %v", passed)
		}

		if err != nil {
			return
		}

		for _, width := range cover.Widths {
			if size := readCopy(t, folder, saved.Key, width).Bounds().Size(); size.X < 1 || size.X > width || size.Y < 1 || size.Y > 2*width {
				t.Errorf("copy %d is %v", width, size)
			}
		}

		if len(fromBase64(t, saved.ThumbHash)) < 6 || len(strings.Fields(saved.Palette)) != 3 || saved.Ratio <= 0 {
			t.Errorf("got %+v", saved)
		}
	})
}
