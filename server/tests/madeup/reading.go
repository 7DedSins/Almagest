package main

import (
	"archive/zip"
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"strings"
)

const chapterStart = "<html xmlns=\"http://www.w3.org/1999/xhtml\" xml:lang=\"en\">"

func writeReading(file string, hostile bool) error {
	var archive bytes.Buffer
	z := zip.NewWriter(&archive)
	title, chapters := "Reading test", 12

	if hostile {
		title, chapters = "Hostile test", 1
	}

	if err := zipPart(z, "mimetype", []byte(mimeType)); err != nil {
		return err
	}

	container := xmlStart + "<container version=\"1.0\" xmlns=\"urn:oasis:names:tc:opendocument:xmlns:container\">" +
		"<rootfiles><rootfile full-path=\"OEBPS/book.opf\" media-type=\"application/oebps-package+xml\"/></rootfiles></container>"

	if err := zipPart(z, "META-INF/container.xml", []byte(container)); err != nil {
		return err
	}

	var manifest, spine, nav strings.Builder
	nav.WriteString(chapterStart + "<head><title>Contents</title></head><body><nav xmlns:epub=\"http://www.idpf.org/2007/ops\" epub:type=\"toc\"><ol>")
	manifest.WriteString("<item id=\"nav\" href=\"nav.xhtml\" media-type=\"application/xhtml+xml\" properties=\"nav\"/>" +
		"<item id=\"style\" href=\"book.css\" media-type=\"text/css\"/><item id=\"picture\" href=\"lamp.png\" media-type=\"image/png\"/>")

	for number := 1; number <= chapters; number++ {
		fmt.Fprintf(&manifest, "<item id=\"c%d\" href=\"chapter%d.xhtml\" media-type=\"application/xhtml+xml\"/>", number, number)
		fmt.Fprintf(&spine, "<itemref idref=\"c%d\"/>", number)

		// Chapter 2 is nested beneath Chapter 1. Other entries are at the top level.
		fmt.Fprintf(&nav, "<li><a href=\"chapter%d.xhtml\">Chapter %d</a>", number, number)

		switch {
		case number == 1 && !hostile:
			nav.WriteString("<ol>")
		case number == 2:
			nav.WriteString("</li></ol></li>")
		default:
			nav.WriteString("</li>")
		}

		var chapter string

		if hostile {
			chapter = hostileChapter
		} else {
			chapter = readingChapter(number)
		}

		if err := zipPart(z, fmt.Sprintf("OEBPS/chapter%d.xhtml", number), []byte(chapter)); err != nil {
			return err
		}
	}

	if !hostile {
		manifest.WriteString("<item id=\"missing\" href=\"missing.xhtml\" media-type=\"application/xhtml+xml\"/>")
		spine.WriteString("<itemref idref=\"missing\"/>")
		nav.WriteString("<li><a href=\"missing.xhtml\">Missing chapter</a></li>")
	}

	nav.WriteString("</ol></nav></body></html>")
	opf := fmt.Sprintf(xmlStart+"<package xmlns=\"http://www.idpf.org/2007/opf\" version=\"3.0\" unique-identifier=\"book-id\">"+
		"<metadata xmlns:dc=\"http://purl.org/dc/elements/1.1/\"><dc:identifier id=\"book-id\">urn:almagest:test:%t</dc:identifier>"+
		"<dc:title>%s</dc:title><dc:language>en</dc:language></metadata><manifest>%s</manifest><spine>%s</spine></package>",
		hostile, title, manifest.String(), spine.String())

	for _, part := range []struct{ name, text string }{
		{"book.opf", opf},
		{"nav.xhtml", nav.String()},
		{"book.css", "p { font-size: 16px; line-height: 24px; }"},
		{"attack.js", "top.almagestAttacked = true;"},
	} {
		if err := zipPart(z, "OEBPS/"+part.name, []byte(part.text)); err != nil {
			return err
		}
	}

	var picture bytes.Buffer
	img := image.NewRGBA(image.Rect(0, 0, 48, 32))

	for y := range 32 {
		for x := range 48 {
			img.SetRGBA(x, y, color.RGBA{R: uint8(80 + x*3), G: uint8(60 + y*4), B: 35, A: 255})
		}
	}

	if err := png.Encode(&picture, img); err != nil {
		return err
	}

	for _, name := range []string{"lamp.png", "unlisted.png"} {
		if err := zipPart(z, "OEBPS/"+name, picture.Bytes()); err != nil {
			return err
		}
	}

	if err := z.Close(); err != nil {
		return err
	}

	return os.WriteFile(file, archive.Bytes(), 0644)
}

func readingChapter(number int) string {
	var chapter strings.Builder
	encoding := xmlStart

	if number == 7 {
		encoding = strings.ReplaceAll(xmlStart, "UTF-8", "windows-1252")
	}

	chapter.WriteString(encoding + chapterStart + "<head><title>Chapter</title><link rel=\"stylesheet\" href=\"book.css\"/></head><body>")
	fmt.Fprintf(&chapter, "<h1>Chapter %d</h1>", number)

	for paragraph := 1; paragraph <= 36; paragraph++ {
		fmt.Fprintf(&chapter, "<p id=\"p%d\">%d.%d The moth keeper opened a painted door. A small lantern waited on the other side. Its light reached across the garden, where the moths rested until dusk.", paragraph, number, paragraph)

		switch {
		case number == 1 && paragraph == 1:
			chapter.WriteString(" <a href=\"chapter5.xhtml#p17\">Visit the painted bridge</a> <a href=\"https://example.org/\">Visit the outside website</a>")
		case number == 2 && paragraph == 1:
			chapter.WriteString(" The&nbsp;lantern burned.<br> Its light was steady.")
		case number == 7 && paragraph == 1:
			// E9 and 80 are the Windows-1252 bytes for an accented e and a euro sign.
			chapter.WriteString(" The caf\xe9 took one \x80 for tea.")
		}

		chapter.WriteString("</p>")
	}

	if number == 1 {
		chapter.WriteString("<img src=\"lamp.png\" alt=\"The lamp\"/><img src=\"unlisted.png\" alt=\"The unlisted lamp\"/>")
	}

	chapter.WriteString("</body></html>")
	return chapter.String()
}

const hostileChapter = chapterStart + `
<head>
	<title>Hostile test</title>
	<base href="https://evil.example/"/>
	<meta http-equiv="refresh" content="0;url=https://evil.example/refresh"/>
	<link rel="preload" href="https://evil.example/preload" as="script"/>
	<link rel="stylesheet" href="https://evil.example/sheet.css"/>
	<script>top.almagestAttacked = true;</script>
	<script src="attack.js"></script>
	<script src="https://evil.example/attack.js"></script>
	<style>
		@import "https://evil.example/import.css";
		@font-face { font-family: Evil; src: url("https://evil.example/font.woff2"); }
		p { font-family: Evil; background: url("https://evil.example/picture"); }
		p { background-image: image-set("https://evil.example/density" 1x); }
	</style>
</head>
<body onload="top.almagestAttacked = true">
	<h1>Hostile test</h1>
	<p>These words should still be here.</p>
	<a href="javascript:top.almagestAttacked=true" target="_top" ping="https://evil.example/ping">Read these words.</a>
	<iframe src="https://evil.example/frame"></iframe>
	<iframe srcdoc="&lt;script>top.almagestAttacked=true&lt;/script>"></iframe>
	<object data="https://evil.example/object"><p>Object fallback.</p></object>
	<embed src="https://evil.example/embed"/>
	<form action="https://evil.example/form"><label>Form words <input name="title"/></label><button>Button words</button></form>
	<img name="fonts" src="/api/v1/home" srcset="https://evil.example/srcset 1x" onerror="top.almagestAttacked=true" alt=""/>
	<svg xmlns="http://www.w3.org/2000/svg" width="12" height="12">
		<script>top.almagestAttacked = true;</script>
		<image href="https://evil.example/svg" width="12" height="12"/>
		<set attributeName="href" to="https://evil.example/set"/>
	</svg>
	<video poster="https://evil.example/poster"><source src="https://evil.example/movie"/>Video fallback.</video>
	<template><script>top.almagestAttacked = true;</script></template>
</body></html>`
