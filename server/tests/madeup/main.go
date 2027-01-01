// Command madeup fills a folder with made-up ebooks, for tests and for screenshots. No title, name or picture in it comes from a real book:
//
//	cd server
//	go run ./tests/madeup -dir /tmp/library -books 500
//
// Book 17 is the same file in every run, and a file that exists stays. So -books 510 after -books 500 adds ten books.
package main

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"errors"
	"flag"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"math"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

var (
	adjectives  = strings.Fields("Amber Ashen Azure Brass Bright Broken Cloudless Copper Crooked Crystal Dappled Distant Dusky Echoing Ember Fallow Feathered Frosted Gentle Glass Green Hollow Honeyed Inked Ivory Lopsided Lunar Mallow Misty Mossy Narrow Opal Paper Quiet Rainlit Reedbound Russet Salted Silver Sleepy Hollowed Tawny Velvet Violet Woven")
	nouns       = strings.Fields("Acorn Alcove Almanac Archipelago Attic Beacon Bell Birch Bloom Bridge Brook Cairn Canal Cart Cistern Clock Clover Cove Cradle Crown Dune Feather Ferry Finch Fjord Flagon Folio Grove Harbor Hearth Hill Honeycomb Inlet Kettle Kite Lantern Ledge Loom Marsh Meadow Mill Moth Orchard Otter Pier Plover Quill Reef Rill Roof Rook Sail Spindle Stair Tarn Thimble Tide Vale Viaduct Weir Wren")
	firstNames  = strings.Fields("Aveli Bressa Caivel Dovri Elvren Fenna Givrel Halvi Ivara Jessa Kivren Liora Maelin Nerra Orven Pellin Quessa Rivel Selka Tavren Ulvi Vessa Wylin Yvera Zelin Amvri Brellin Cevra Delvin Erravi Felvor Gavren Hessa Ilvara Jovren Kellvi Levrin Merren Noveli Osvara")
	familyNames = strings.Fields("Ashquill Bellfen Bramblewick Brookveil Cairnfold Clovermere Copperwren Dapplefen Dewhollow Driftvale Dunethorn Emberquay Fernspindle Firthbloom Flintmoss Glassmere Glowmarsh Gorsewick Havenreed Hushgrove Inkbrook Ivyford Kestrelmire Lanternhush Larkfen Loomvale Marshbell Millwillow Mistquill Mothspire Mossquay Nettleford Otterbloom Pebbleweir Rainwold Reedhollow Rillthorn Thimblebay Velvettarn Willowcairn")

	titlePatterns = [...]string{"The %s %s", "Beyond the %s %s", "A Letter from the %s %s", "Under the %s %s", "Keeping the %s %s"}
	seriesSizes   = [...]int{1, 5, 3, 4, 2, 6, 7, 8, 9, 10, 9, 16}
	subjects      = [...]string{"Lantern maps", "Tide gardens", "Moth post", "Cloud keeping", "Bell ferries", "Moss clocks", "Kite markets"}
	sentences     = [...]string{
		"The moth keeper found a blue stair folded into a seed.",
		"A small ferry carried the evening bell across the meadow.",
		"By dawn, the reeds had woven a pocket for the moon.",
		"The map grew a new corner whenever rain touched it.",
		"A kettle waited at the gate with a message for the wind.",
		"At the market, three kites traded shadows for tiny maps.",
	}
)

const (
	mimeType = "application/epub+zip"
	xmlStart = "<?xml version=\"1.0\" encoding=\"UTF-8\"?>\n"
)

// bookPlan says what a book is. Series and position are 0 for a book that stands alone.
type bookPlan struct {
	ending                   string // ".epub", ".pdf", ".mobi" or ".azw3".
	series, position, author int
}

func main() {
	dir := flag.String("dir", "", "an existing folder")
	count := flag.Int("books", 500, "how many books")
	reading := flag.String("reading", "", "write one EPUB for reader tests")
	hostile := flag.String("hostile", "", "write one EPUB for hostile reader tests")
	flag.Parse()

	if *reading != "" || *hostile != "" {
		for _, book := range []struct {
			file    string
			hostile bool
		}{{*reading, false}, {*hostile, true}} {
			if book.file == "" {
				continue
			}

			if err := writeReading(book.file, book.hostile); err != nil {
				fmt.Fprintln(os.Stderr, err)
				os.Exit(1)
			}
		}

		return
	}

	info, err := os.Stat(*dir)

	if err != nil || !info.IsDir() || *count < 1 {
		fmt.Fprintln(os.Stderr, "give an existing folder with -dir, and at least one book with -books")
		os.Exit(1)
	}

	series, err := fill(*dir, *count)

	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}

	fmt.Printf("%d books, %d series\n", *count, series)
}

// planFor gives the format, series position and main author for a number, such as book 15 in series 1.
func planFor(number int) bookPlan {
	block, slot := (number-1)/100, (number-1)%100+1

	if slot <= 14 {
		return bookPlan{ending: ".epub", author: 59 + slot}
	}

	// The six format samples and the first fourteen slots leave eighty books for series.
	half, within := (slot-1)/50, (slot-1)%50+1

	if within >= 47 && within <= 49 {
		endings := [...]string{".pdf", ".mobi", ".azw3"}

		return bookPlan{ending: endings[within-47], author: 74 + half*3 + within - 47}
	}

	rank := slot - 14

	if slot >= 50 {
		rank -= 3
	}

	if slot == 100 {
		rank -= 3
	}

	for index, size := range seriesSizes {
		if rank <= size {
			series := block*len(seriesSizes) + index + 1

			return bookPlan{ending: ".epub", series: series, position: rank, author: (series - 1) % 60}
		}

		rank -= size
	}

	panic("series sizes do not cover the plan")
}

// fill writes the books and gives the number of series, for example 60 for 500 books.
func fill(dir string, count int) (series int, err error) {
	const workers = 8
	var group sync.WaitGroup
	// Each worker writes only to its own places in this list, so no lock is needed.
	failures := make([]error, count)

	for worker := range workers {
		// The first worker makes the books 1, 9, 17 and so on.
		group.Go(func() {
			for i := worker; i < count; i += workers {
				failures[i] = writeBook(dir, i+1, planFor(i+1))
			}
		})
	}

	group.Wait()

	for number := 1; number <= count; number++ {
		series = max(series, planFor(number).series)
	}

	return series, errors.Join(failures...)
}

// nameFrom gives a name such as "The Amber Acorn" and adds a number when the word pairs repeat.
func nameFrom(index int, pattern string) string {
	adjective := index % len(adjectives)
	// The step spreads each block of adjectives across different nouns.
	noun := (index/len(adjectives) + adjective*7) % len(nouns)
	name := fmt.Sprintf(pattern, adjectives[adjective], nouns[noun])
	cycle := index / (len(adjectives) * len(nouns))

	if cycle > 0 {
		name += " " + strconv.Itoa(cycle+1)
	}

	return name
}

// authorName joins two invented names, such as "Aveli Ashquill" for index zero.
func authorName(index int) string {
	first := index % len(firstNames)
	family := (index*7 + index/len(firstNames)) % len(familyNames)

	return firstNames[first] + " " + familyNames[family]
}

// writeBook adds one planned file, such as special/book-3.epub, if its path is free.
func writeBook(dir string, number int, plan bookPlan) error {
	random := rand.New(rand.NewPCG(uint64(number), 0))
	title := nameFrom(number-1, titlePatterns[random.IntN(len(titlePatterns))])
	authors := []string{authorName(plan.author)}
	description := ""

	if number%15 == 0 {
		other := (plan.author + 1 + random.IntN(79)) % 80
		authors = append(authors, authorName(other))
	}

	if number%6 != 0 {
		start := random.IntN(len(sentences))
		var lines []string

		for offset := range 1 + random.IntN(4) {
			lines = append(lines, sentences[(start+offset)%len(sentences)])
		}

		description = strings.Join(lines, " ")
	}

	path := filepath.Join(dir, authors[0], title+plan.ending)

	if number%7 == 0 {
		path = filepath.Join(dir, title+plan.ending)
	}

	if number >= 3 && number <= 9 {
		path = filepath.Join(dir, "special", fmt.Sprintf("book-%d.epub", number))

		switch number {
		case 3:
			title = `<img src=x onerror="document.title='bad'">`
			authors[0] = "<b>Bold</b> & Sons"
			description = "<script>document.title='bad'</script>"
		case 4:
			title = strings.Repeat("Beyond the Lantern River ", 14) + "Oxbows"
		case 5:
			title = strings.Repeat("Lanternmoths", 10)
		case 7:
			title = "\u6708\u306e\u706f\u53f0\u3068\u96f2\u306e\u5730\u56f3"
			authors[0] = "\u971c\u539f \u706f\u7fbd"
		case 8:
			title = "\u062e\u0631\u064a\u0637\u0629 \u0641\u0648\u0627\u0646\u064a\u0633 \u0627\u0644\u063a\u064a\u0645"
			authors[0] = "\u0646\u064a\u0631\u0627 \u0648\u0631\u0642\u064a"
		case 9:
			title = "Za\u017c\u00f3\u0142\u0107 g\u0119\u015bl\u0105 ja\u017a\u0144"
		}
	}

	if _, err := os.Stat(path); err == nil {
		return nil
	}

	var data []byte

	switch plan.ending {
	case ".pdf":
		data = pdf(title, authors[0])
	case ".mobi", ".azw3":
		// Both format checks accept BOOKMOBI starting at byte 60.
		data = make([]byte, 320)
		copy(data, title)
		copy(data[60:], "BOOKMOBI")
	default:
		archive, err := epub(number, plan, title, authors, description, random)

		if err != nil {
			return fmt.Errorf("make EPUB %q: %w", path, err)
		}

		data = archive

		if number == 6 {
			data = data[:len(data)/2]
		}
	}

	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("make folder for %q: %w", path, err)
	}

	if err := os.WriteFile(path, data, 0o644); err != nil {
		return fmt.Errorf("save book %d: %w", number, err)
	}

	return nil
}

// xmlText turns "<b>" into "&lt;b&gt;" for an XML element or attribute.
func xmlText(value string) string {
	var escaped strings.Builder
	// A strings.Builder always accepts the bytes written to it.
	_ = xml.EscapeText(&escaped, []byte(value))

	return escaped.String()
}

// seriesXML gives the OPF fields for a plan, such as a collection at position 2.5.
func seriesXML(plan bookPlan) string {
	if plan.series == 0 {
		return ""
	}

	name := xmlText(nameFrom(plan.series-1, "The %s %s Tales"))
	position := strconv.Itoa(plan.position)

	// Series 10 and 19 exercise fractional positions in both metadata styles.
	if (plan.series%20 == 10 || plan.series%20 == 19) && plan.position >= 3 {
		// The extra story fits between volumes 2 and 3, so the next book is volume 3.
		position = "2.5"

		if plan.position > 3 {
			position = strconv.Itoa(plan.position - 1)
		}
	}

	if plan.series%2 == 0 {
		return fmt.Sprintf("<meta name=\"calibre:series\" content=\"%s\"/>\n<meta name=\"calibre:series_index\" content=\"%s\"/>\n", name, position)
	}

	return fmt.Sprintf(`<meta property="belongs-to-collection" id="series">%s</meta>
<meta refines="#series" property="collection-type">series</meta>
<meta refines="#series" property="group-position">%s</meta>
`, name, position)
}

// epub gives a complete EPUB 3 ZIP, such as book 8 with its cover left out.
func epub(number int, plan bookPlan, title string, authors []string, description string, random *rand.Rand) ([]byte, error) {
	var archive bytes.Buffer
	z := zip.NewWriter(&archive)
	// An EPUB begins with this part, not compressed.
	if err := zipPart(z, "mimetype", []byte(mimeType)); err != nil {
		return nil, err
	}

	const container = xmlStart + `<container version="1.0" xmlns="urn:oasis:names:tc:opendocument:xmlns:container">
<rootfiles><rootfile full-path="OEBPS/book.opf" media-type="application/oebps-package+xml"/></rootfiles>
</container>`
	const nav = xmlStart + `<html xmlns="http://www.w3.org/1999/xhtml" xmlns:epub="http://www.idpf.org/2007/ops" xml:lang="en">
<head><title>Contents</title></head>
<body><nav epub:type="toc"><h1>Contents</h1><ol><li><a href="chapter.xhtml">Chapter one</a></li></ol></nav></body>
</html>`

	language := "en"
	chapterText := sentences[random.IntN(len(sentences))] + " " + sentences[(number-1)%len(sentences)]

	switch {
	case number%19 == 0:
		language = "de"
		chapterText = "Die kleine Motte fand eine Treppe aus Mondlicht. Am Morgen trug sie die Treppe zum Fluss."
	case number%23 == 0:
		language = "fr"
		chapterText = "Une petite barque portait une cloche de brume. Le vent lui montra le chemin du jardin."
	}

	var opf strings.Builder
	fmt.Fprintf(&opf, xmlStart+`<package xmlns="http://www.idpf.org/2007/opf" version="3.0" unique-identifier="book-id">
<metadata xmlns:dc="http://purl.org/dc/elements/1.1/">
<dc:identifier id="book-id">urn:uuid:%08x-4a7e-4d55-8000-%012x</dc:identifier>
<dc:title>%s</dc:title>
<dc:language>%s</dc:language>
<dc:publisher>Thimblefen Press</dc:publisher>
<dc:date>%04d-%02d-%02d</dc:date>
<meta property="dcterms:modified">2020-01-01T00:00:00Z</meta>
`, uint64(number)>>48, uint64(number)&0xffffffffffff, xmlText(title), language,
		1980+random.IntN(40), 1+random.IntN(12), 1+random.IntN(28))

	for _, author := range authors {
		fmt.Fprintf(&opf, "<dc:creator>%s</dc:creator>\n", xmlText(author))
	}

	if description != "" {
		fmt.Fprintf(&opf, "<dc:description>%s</dc:description>\n", xmlText(description))
	}

	start := random.IntN(len(subjects))

	for offset := range 2 + random.IntN(2) {
		fmt.Fprintf(&opf, "<dc:subject>%s</dc:subject>\n", subjects[(start+offset)%len(subjects)])
	}

	opf.WriteString(seriesXML(plan))
	opf.WriteString(`</metadata>
<manifest>
<item id="nav" href="nav.xhtml" media-type="application/xhtml+xml" properties="nav"/>
<item id="chapter" href="chapter.xhtml" media-type="application/xhtml+xml"/>
`)

	// Three files in each group of fifty are not EPUBs. The broken EPUB still takes its turn.
	epubNumber := number - 3*((number-1)/50)

	if number%50 == 0 {
		epubNumber -= 3
	}

	hasCover := epubNumber%8 != 0

	if hasCover {
		opf.WriteString(`<item id="cover" href="cover.jpg" media-type="image/jpeg" properties="cover-image"/>
`)
	}

	opf.WriteString("</manifest>\n<spine><itemref idref=\"chapter\"/></spine>\n</package>")
	chapter := fmt.Sprintf(xmlStart+`<html xmlns="http://www.w3.org/1999/xhtml" xml:lang="%s">
<head><title>%s</title></head>
<body><h1>%s</h1><p>%s</p></body>
</html>`, language, xmlText(title), xmlText(title), xmlText(chapterText))

	for _, part := range []struct{ name, text string }{
		{"META-INF/container.xml", container},
		{"OEBPS/book.opf", opf.String()},
		{"OEBPS/nav.xhtml", nav},
		{"OEBPS/chapter.xhtml", chapter},
	} {
		if err := zipPart(z, part.name, []byte(part.text)); err != nil {
			return nil, err
		}
	}

	if hasCover {
		var cover bytes.Buffer

		if err := jpeg.Encode(&cover, coverImage(random), &jpeg.Options{Quality: 80}); err != nil {
			return nil, fmt.Errorf("encode cover: %w", err)
		}

		if err := zipPart(z, "OEBPS/cover.jpg", cover.Bytes()); err != nil {
			return nil, err
		}
	}

	if err := z.Close(); err != nil {
		return nil, fmt.Errorf("finish ZIP: %w", err)
	}

	return archive.Bytes(), nil
}

// zipPart adds one file such as "OEBPS/book.opf". The date is fixed, so the same book always has the same bytes.
func zipPart(z *zip.Writer, name string, data []byte) error {
	part, err := z.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Store, Modified: time.Date(2020, time.January, 1, 0, 0, 0, 0, time.UTC)})

	if err != nil {
		return fmt.Errorf("add %q to the ZIP: %w", name, err)
	}

	_, err = part.Write(data)

	return err
}

// coverImage draws a 400 by 600 gradient with four circles from the book's random seed.
func coverImage(random *rand.Rand) *image.RGBA {
	const width, height = 400, 600
	picture := image.NewRGBA(image.Rect(0, 0, width, height))
	top := [3]int{random.IntN(180), random.IntN(180), random.IntN(180)}
	bottom := [3]int{76 + random.IntN(180), 76 + random.IntN(180), 76 + random.IntN(180)}

	for y := range height {
		r := uint8((top[0]*(height-1-y) + bottom[0]*y) / (height - 1))
		g := uint8((top[1]*(height-1-y) + bottom[1]*y) / (height - 1))
		b := uint8((top[2]*(height-1-y) + bottom[2]*y) / (height - 1))
		row := picture.Pix[y*picture.Stride : (y+1)*picture.Stride]

		for x := 0; x < len(row); x += 4 {
			row[x], row[x+1], row[x+2], row[x+3] = r, g, b, 255
		}
	}

	for range 4 {
		x, y := random.IntN(width), random.IntN(height)
		radius := 30 + random.IntN(135)
		ink := image.NewUniform(color.RGBA{R: uint8(random.IntN(256)), G: uint8(random.IntN(256)), B: uint8(random.IntN(256)), A: 255})

		for dy := -radius; dy <= radius; dy++ {
			// The circle equation gives the width of each horizontal slice.
			dx := int(math.Sqrt(float64(radius*radius - dy*dy)))
			draw.Draw(picture, image.Rect(x-dx, y+dy, x+dx+1, y+dy+1), ink, image.Point{}, draw.Src)
		}
	}

	return picture
}

// pdf gives a two-page PDF with its title and author in the document information.
func pdf(title, author string) []byte {
	objects := []string{
		"<< /Type /Catalog /Pages 2 0 R /Lang (en) >>",
		"<< /Type /Pages /Kids [3 0 R 4 0 R] /Count 2 /MediaBox [0 0 300 450] /Resources << >> >>",
		"<< /Type /Page /Parent 2 0 R >>",
		"<< /Type /Page /Parent 2 0 R >>",
		fmt.Sprintf("<< /Title <%x> /Author <%x> >>", title, author),
	}

	var data bytes.Buffer
	data.WriteString("%PDF-1.4\n")
	offsets := make([]int, len(objects))

	for index, object := range objects {
		offsets[index] = data.Len()
		fmt.Fprintf(&data, "%d 0 obj\n%s\nendobj\n", index+1, object)
	}

	table := data.Len()
	fmt.Fprintf(&data, "xref\n0 %d\n0000000000 65535 f \n", len(objects)+1)

	for _, offset := range offsets {
		// An xref line is 20 bytes including the space and newline at the end.
		fmt.Fprintf(&data, "%010d 00000 n \n", offset)
	}

	fmt.Fprintf(&data, "trailer\n<< /Size %d /Root 1 0 R /Info 5 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(objects)+1, table)

	return data.Bytes()
}
