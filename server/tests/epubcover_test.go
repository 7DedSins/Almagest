package tests

import (
	"archive/zip"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/7DedSins/Almagest/server/internal/bookfile"
	"github.com/7DedSins/Almagest/server/internal/meta"
)

// These are no whole pictures, but they begin like one. The reader of an EPUB does not look further.
const (
	pictureA = "\xff\xd8\xff\xe0 picture A"
	pictureB = "\x89PNG\r\n\x1a\n picture B"
	pictureC = "GIF89a picture C"
)

// coverOPF is a package document with this in <metadata>, these items and this behind the spine.
func coverOPF(metadata, items, guide string) string {
	return `<?xml version="1.0" encoding="utf-8"?><package xmlns="http://www.idpf.org/2007/opf" version="3.0"><metadata xmlns:dc="http://purl.org/dc/elements/1.1/"><dc:title>T</dc:title>` + metadata +
		`</metadata><manifest>` + items + `</manifest><spine><itemref idref="a"/></spine>` + guide + `</package>`
}

func item(id, href, kind, more string) string {
	return `<item id="` + id + `" href="` + href + `" media-type="` + kind + `" ` + more + `/>`
}

func page(body string) string {
	return `<?xml version="1.0"?><!DOCTYPE html><html xmlns="http://www.w3.org/1999/xhtml"><head><title>x</title></head><body>` + body + `</body></html>`
}

func TestEPUBCover(t *testing.T) {
	const jpg, xhtml = "image/jpeg", "application/xhtml+xml"
	const old = `<meta name="cover" content="c"/>`
	const guide = `<guide><reference type="toc" href="toc.xhtml"/><reference type="Cover" title="x" href="titlepage.xhtml#top"/></guide>`
	a := zipPart{name: "OEBPS/images/a.jpg", data: pictureA}
	b := zipPart{name: "OEBPS/b.png", data: pictureB}
	c := zipPart{name: "c.gif", data: pictureC}
	itemA, itemB := item("c", "images/a.jpg", jpg, ""), item("b", "b.png", "image/png", "")
	newA := item("x", "images/a.jpg", jpg, `properties="svg cover-image"`)

	for name, row := range map[string]struct {
		document string
		parts    []zipPart
		want     string
	}{
		"nothing":            {coverOPF("", itemA+itemB, ""), []zipPart{a, b}, ""},
		"new way":            {coverOPF("", itemB+newA, ""), []zipPart{a, b}, pictureA},
		"old way":            {coverOPF(old, itemB+itemA, ""), []zipPart{a, b}, pictureA},
		"new before old":     {coverOPF(`<meta name="cover" content="b"/>`, itemB+newA, ""), []zipPart{a, b}, pictureA},
		"path in the meta":   {coverOPF(`<meta name="cover" content="images/a.jpg"/>`, itemB, ""), []zipPart{a, b}, pictureA},
		"meta before the id": {coverOPF(`<meta content="b" name="cover"/>`, itemB+item("cover", "images/a.jpg", jpg, ""), ""), []zipPart{a, b}, pictureB},
		"only the id":        {coverOPF("", itemB+item("Cover-Image", "images/a.jpg", jpg, ""), ""), []zipPart{a, b}, pictureA},
		"only the name":      {coverOPF("", itemB+item("z", "Cover.JPG", jpg, ""), ""), []zipPart{{name: "OEBPS/Cover.JPG", data: pictureA}, b}, pictureA},
		"only a page":        {coverOPF("", itemB+item("cover", "text/one.xhtml", xhtml, ""), ""), []zipPart{b, {name: "OEBPS/text/one.xhtml", data: page(`<img src="../b.png"/>`)}}, pictureB},
		"a name like it":     {coverOPF("", itemB+item("discover", "discover.jpg", jpg, "")+item("cover", "style.css", "text/css", ""), ""), []zipPart{{name: "OEBPS/style.css", data: "p {}"}, {name: "OEBPS/discover.jpg", data: pictureA}, b}, ""},
		"page in the guide":  {coverOPF("", itemA, guide), []zipPart{a, {name: "OEBPS/titlepage.xhtml", data: page(`<div><img alt="x" src="images/a.jpg"/></div>`), method: zip.Deflate}}, pictureA},
		"svg in the page":    {coverOPF("", itemA, guide), []zipPart{a, {name: "OEBPS/titlepage.xhtml", data: page(`<svg xmlns="http://www.w3.org/2000/svg" xmlns:xlink="http://www.w3.org/1999/xlink"><image width="6" xlink:href="images/a.jpg"/></svg>`)}}, pictureA},
		"guide after meta":   {coverOPF(`<meta name="cover" content="b"/>`, itemB, guide), []zipPart{a, b, {name: "OEBPS/titlepage.xhtml", data: page(`<img src="images/a.jpg"/>`)}}, pictureB},
		"guide is a picture": {coverOPF("", "", `<guide><reference type="cover" href="b.png"/></guide>`), []zipPart{b}, pictureB},
		"page in a folder": {coverOPF(old, item("c", "text/cover.xhtml", xhtml, ""), ""), []zipPart{b, c, {name: "OEBPS/text/cover.xhtml",
			data: page(`<img src="data:image/png;base64,xx"/><img src="../../c.gif"/><img src="../b.png"/>`)}}, pictureC},
		"svg file":             {coverOPF(old, item("c", "c.svg", "image/svg+xml", ""), ""), []zipPart{b, {name: "OEBPS/c.svg", data: `<svg xmlns="http://www.w3.org/2000/svg"><image href="b.png"/></svg>`}}, pictureB},
		"svg without picture":  {coverOPF(old, item("c", "c.svg", "image/svg+xml", "")+item("cover", "b.png", "image/png", ""), ""), []zipPart{b, {name: "OEBPS/c.svg", data: `<svg/>`}}, pictureB},
		"page in a page":       {coverOPF(old, item("c", "one.xhtml", xhtml, ""), ""), []zipPart{b, {name: "OEBPS/one.xhtml", data: page(`<img src="two.xhtml"/>`)}, {name: "OEBPS/two.xhtml", data: page(`<img src="b.png"/>`)}}, ""},
		"percent signs":        {coverOPF(old, item("c", "my%20cover%C3%A9.jpg", jpg, ""), ""), []zipPart{{name: "OEBPS/my cover\u00e9.jpg", data: pictureA}}, pictureA},
		"real percent sign":    {coverOPF(old, item("c", "100%25.jpg", jpg, ""), ""), []zipPart{{name: "OEBPS/100%25.jpg", data: pictureA}, {name: "OEBPS/100%.jpg", data: pictureB}}, pictureA},
		"outside the folder":   {coverOPF(old, item("c", "../c.gif", "image/gif", ""), ""), []zipPart{c}, pictureC},
		"outside the book":     {coverOPF(old, item("c", "../../../c.gif", "image/gif", ""), ""), []zipPart{{name: "x.gif", data: pictureC}}, ""},
		"part is missing":      {coverOPF(old, itemA+item("cover", "b.png", "image/png", ""), ""), []zipPart{b}, pictureB},
		"part is no picture":   {coverOPF(old, itemA+item("cover", "b.png", "image/png", ""), ""), []zipPart{{name: a.name, data: "scrambled"}, b}, pictureB},
		"part is damaged":      {coverOPF(old, itemA+item("cover", "b.png", "image/png", ""), ""), []zipPart{{name: a.name, data: pictureA, method: zip.Deflate, change: func(h *zip.FileHeader) { h.CRC32++ }}, b}, pictureB},
		"damaged behind it":    {strings.Replace(coverOPF(old, itemA, ""), "</manifest>", "</x>", 1), []zipPart{a}, pictureA},
		"item without a place": {coverOPF(old, `<item id="c"/>`+itemA, ""), []zipPart{a}, ""},
		"href without a file":  {coverOPF(old, item("c", "#top", jpg, ""), ""), []zipPart{a}, ""},
	} {
		info, err := readEPUB(t, epub(t, row.document, row.parts...), bookfile.DefaultLimits())

		if err != nil || string(info.Cover) != row.want || info.Title != "T" {
			t.Errorf("%s: cover %q, title %q, %v, want %q", name, info.Cover, info.Title, err, row.want)
		}
	}
}

// TestEPUBCoverLocked: some shops leave the cover readable. A scrambled one is no picture.
func TestEPUBCoverLocked(t *testing.T) {
	document := coverOPF(`<meta name="cover" content="c"/>`, item("c", "b.png", "image/png", ""), "")

	for _, data := range []string{pictureB, "\x01\x02scrambled"} {
		info, err := readEPUB(t, epub(t, document, zipPart{name: "OEBPS/b.png", data: data}, zipPart{name: "META-INF/sinf.xml", data: "<x/>"}), bookfile.DefaultLimits())
		wantBookError(t, err, bookfile.ErrProtected)
		storeWant(t, string(info.Cover), map[bool]string{true: pictureB}[data == pictureB])
	}
}

func TestEPUBCoverLimits(t *testing.T) {
	document := coverOPF(`<meta name="cover" content="c"/>`, item("c", "b.png", "image/png", ""), "")
	limits := bookfile.DefaultLimits()

	for _, extra := range []int{0, 1} {
		limits.Picture = 1000
		data := pictureB + strings.Repeat("x", 1000-len(pictureB)+extra)
		info, err := readEPUB(t, epub(t, document, zipPart{name: "OEBPS/b.png", data: data}), limits)
		storeOK(t, err)
		storeWant(t, len(info.Cover), map[int]int{0: 1000, 1: 0}[extra])
	}

	// A thousand pages that promise a cover must not all be opened.
	var items strings.Builder
	var parts []zipPart

	for i := range 1000 {
		name := fmt.Sprintf("p%d.jpg", i)
		items.WriteString(item("cover", name, "image/jpeg", `properties="cover-image"`))
		parts = append(parts, zipPart{name: "OEBPS/" + name, data: strings.Repeat("no picture", 1000)})
	}

	file := openBook(t, t.Context(), fakeBook(epub(t, coverOPF("", items.String(), ""), parts...)), bookfile.DefaultLimits())
	info, err := meta.EPUB(file)
	storeOK(t, err)
	storeWant(t, len(info.Cover), 0)

	if questions := file.Usage().Questions; questions > 25 {
		t.Errorf("%d questions", questions)
	}
}

func TestEPUBCoverStorageFailsAnywhere(t *testing.T) {
	picture := pictureB + strings.Repeat("0123456789", 300)
	content := epub(t, coverOPF(`<meta name="cover" content="c"/>`, item("c", "b.png", "image/png", ""), ""), zipPart{name: "OEBPS/b.png", data: picture})
	limits := bookfile.DefaultLimits()
	limits.Block, limits.Blocks = 100, 4
	file := openBook(t, t.Context(), fakeBook(content), limits)
	info, err := meta.EPUB(file)
	storeOK(t, err)
	storeWant(t, string(info.Cover), picture)

	for good := range file.Usage().Questions {
		fake := fakeBook(content)
		fake.setSequence("ReadAt", append(make([]fakePlan, good), fakePlan{err: errStorage, remaining: -1})...)
		info, err := meta.EPUB(openBook(t, t.Context(), fake, limits))

		if !errors.Is(err, errStorage) || info.Title != "" || info.Cover != nil {
			t.Errorf("after %d good questions: %q, %v, want the error of the storage", good, info.Title, err)
		}
	}
}
