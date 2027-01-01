package tests

import (
	"archive/zip"
	"bytes"
	"compress/gzip"
	"fmt"
	"hash/crc32"
	"io"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

type partsAnswer struct {
	Version string
	Parts   []struct {
		Name string
		Size int64
	}
}

// bookParts are the parts that every EPUB needs, and the given ones behind them.
func bookParts(extra ...zipPart) []zipPart {
	return append([]zipPart{{name: "mimetype", data: "application/epub+zip"}, {name: "META-INF/container.xml", data: container}, {name: "OEBPS/content.opf", data: opf("")}}, extra...)
}

func (d *downloadTest) parts(fileID string, rest ...string) *httptest.ResponseRecorder {
	return d.get("/api/v1/files/"+fileID+"/parts"+strings.Join(rest, ""), d.bob)
}

// copied waits until the book is on the server.
func (d *downloadTest) copied(t *testing.T, name string) (fileID string) {
	t.Helper()
	fileID, _ = d.file(t, name)
	d.copyState(t, "POST", fileID)

	for begin := time.Now(); d.copyState(t, "GET", fileID).State != "READY"; time.Sleep(5 * time.Millisecond) {
		if time.Since(begin) > 20*time.Second {
			t.Fatalf("%s is still %s", name, d.copyState(t, "GET", fileID))
		}
	}

	return fileID
}

func TestBookParts(t *testing.T) {
	chapter := "<html><body>" + strings.Repeat("<p>An evening on Mars.</p>", 100) + "</body></html>"
	picture := strings.Repeat("\x89PNG\x00\xff", 400)
	secret := "Hidden-Name"
	d := newDownloadTest(t, map[string]string{"A.epub": makeZip(t, bookParts(
		zipPart{name: "OEBPS/", data: ""}, zipPart{name: "OEBPS/" + secret + ".xhtml", data: chapter, method: zip.Deflate},
		zipPart{name: "OEBPS/p.png", data: picture}, zipPart{name: "OEBPS/short.css", data: "p{}"}, zipPart{name: "OEBPS/empty.html", data: ""},
		zipPart{name: "OEBPS/run.js", data: strings.Repeat("alert(1);", 200)})...), "B.kepub.epub": makeZip(t, bookParts()...)})
	id, _ := d.file(t, "A.epub")

	// Before the copy is complete, nothing is sent, and asking starts no copy.
	wantProblem(t, d.parts(id), 409, "copy-needed")
	wantProblem(t, d.parts(id, "/", strings.Repeat("a", 32), "/0"), 409, "copy-needed")
	storeWant(t, d.copyState(t, "GET", id).State, "NONE")
	d.copied(t, "A.epub")
	list := decodeAnswer[partsAnswer](t, d.parts(id), 200)
	var names []string

	for _, part := range list.Parts {
		names = append(names, fmt.Sprint(part.Name, " ", part.Size))
	}

	storeWant(t, names, []string{"mimetype 20", fmt.Sprint("META-INF/container.xml ", len(container)), fmt.Sprint("OEBPS/content.opf ", len(opf(""))),
		fmt.Sprint("OEBPS/"+secret+".xhtml ", len(chapter)), "OEBPS/p.png 2400", "OEBPS/short.css 3", "OEBPS/empty.html 0", "OEBPS/run.js 1800"})
	storeWant(t, len(list.Version), 32)
	part := func(number string, headers ...string) *httptest.ResponseRecorder {
		return d.get("/api/v1/files/"+id+"/parts/"+list.Version+"/"+number, d.bob, headers...)
	}

	for number, want := range []string{"application/epub+zip", container, opf(""), chapter, picture, "p{}", "", strings.Repeat("alert(1);", 200)} {
		w := part(fmt.Sprint(number))

		if w.Code != 200 || w.Body.String() != want {
			t.Errorf("part %d = %d with %d bytes, want %d bytes", number, w.Code, w.Body.Len(), len(want))
		}

		// Whatever a stranger put into the book: a browser that opens this address shows nothing and runs nothing.
		for name, value := range map[string]string{"Content-Type": "application/octet-stream", "X-Content-Type-Options": "nosniff", "Content-Disposition": "attachment",
			"Cross-Origin-Resource-Policy": "same-origin", "Cache-Control": "private, no-store", "Content-Length": fmt.Sprint(len(want)), "Content-Encoding": ""} {
			if got := w.Header().Values(name); strings.Join(got, "|") != value {
				t.Errorf("part %d has %s: %q, want %q", number, name, got, value)
			}
		}

		if policy := w.Header().Values("Content-Security-Policy"); len(policy) != 1 || !strings.HasPrefix(policy[0], "sandbox; default-src 'none'") {
			t.Errorf("part %d has the policy %q", number, policy)
		}
	}

	// Texts are packed when the browser can unpack them. Pictures and scripts are not.
	for number, packed := range map[string]bool{"3": true, "4": false, "5": false, "7": false} {
		w := part(number, "Accept-Encoding", "br, gzip")
		storeWant(t, w.Header().Get("Content-Encoding") == "gzip", packed)

		if packed {
			unpacked, err := gzip.NewReader(bytes.NewReader(w.Body.Bytes()))
			storeOK(t, err)
			text, err := io.ReadAll(unpacked)
			storeOK(t, err)
			storeWant(t, string(text) == chapter && w.Body.Len() < len(chapter)/5, true)
			storeWant(t, []string{w.Header().Get("Vary"), w.Header().Get("Content-Length")}, []string{"Accept-Encoding", fmt.Sprint(w.Body.Len())})
		}
	}

	storeWant(t, part("3", "Accept-Encoding", "gzip;q=0").Header().Get("Content-Encoding"), "")

	for _, number := range []string{"8", "99999999999999999999", "-1", "+1", "01", "1x", "x", "%20", "1.0"} {
		wantProblem(t, part(number), 404, "not-found")
	}

	// Another version is another file. The page then asks for the list again.
	wantProblem(t, d.parts(id, "/", strings.Repeat("0", 32), "/0"), 409, "file-changed")
	wantProblem(t, d.parts(id, "/", list.Version[:31], "/0"), 409, "file-changed")
	wantProblem(t, d.parts(id, "?x=1"), 400, "bad-query")
	head := d.send("HEAD", "/api/v1/files/"+id+"/parts/"+list.Version+"/3", "", "Authorization", d.bob)
	storeWant(t, []string{fmt.Sprint(head.Code, head.Body.Len()), head.Header().Get("Content-Length")}, []string{"200 0", fmt.Sprint(len(chapter))})
	storeWant(t, decodeAnswer[partsAnswer](t, d.parts(d.copied(t, "B.kepub.epub")), 200).Parts[0].Name, "mimetype")

	if log := d.log.String(); strings.Contains(log, secret) || strings.Contains(log, "A.epub") {
		t.Errorf("the log has a name: %s", log)
	}
}

// TestBookPartsRefused: every kind of bad book has its own answer, and never half a chapter.
func TestBookPartsRefused(t *testing.T) {
	locked := `<encryption xmlns="urn:oasis:names:tc:opendocument:xmlns:container"><EncryptedData xmlns="http://www.w3.org/2001/04/xmlenc#"><EncryptionMethod Algorithm="http://www.w3.org/2001/04/xmlenc#aes128-cbc"/></EncryptedData></encryption>`
	fonts := strings.ReplaceAll(locked, "http://www.w3.org/2001/04/xmlenc#aes128-cbc", "http://www.idpf.org/2008/embedding")
	wrong := func(h *zip.FileHeader) { h.CRC32++ }
	long := func(h *zip.FileHeader) { h.UncompressedSize64 = 10 }
	password := func(h *zip.FileHeader) { h.Flags |= 1 }
	strange := func(h *zip.FileHeader) { h.Method = 99 }
	d := newDownloadTest(t, map[string]string{
		"locked.epub": makeZip(t, bookParts(zipPart{name: "META-INF/encryption.xml", data: locked})...),
		"fonts.epub":  makeZip(t, bookParts(zipPart{name: "META-INF/encryption.xml", data: fonts})...),
		"parts.epub": makeZip(t, bookParts(zipPart{name: "a.xhtml", data: "wrong sum", change: wrong}, zipPart{name: "b.xhtml", data: strings.Repeat("lies ", 50), method: zip.Deflate, change: long},
			zipPart{name: "c.xhtml", data: "secret", change: password}, zipPart{name: "d.xhtml", data: "odd", change: strange},
			zipPart{name: "bomb.xhtml", data: strings.Repeat("0", 3<<20), method: zip.Deflate}, zipPart{name: "fine.xhtml", data: "fine"})...),
		"text.epub": "this is no book at all, only some words",
		"book.pdf":  "%PDF-1.4\n%%EOF",
	})
	wantProblem(t, d.parts(d.copied(t, "locked.epub")), 422, "book-locked")
	// Scrambled fonts are no lock.
	storeWant(t, d.parts(d.copied(t, "fonts.epub")).Code, 200)
	wantProblem(t, d.parts(d.copied(t, "text.epub")), 422, "book-broken")
	wantProblem(t, d.parts(d.copied(t, "book.pdf")), 422, "book-unsupported")
	id := d.copied(t, "parts.epub")
	list := decodeAnswer[partsAnswer](t, d.parts(id), 200)

	for number, want := range map[int]string{3: "book-broken", 4: "book-broken", 5: "book-locked", 6: "book-unsupported", 7: "book-too-large"} {
		wantProblem(t, d.parts(id, "/", list.Version, "/", fmt.Sprint(number)), 422, want)
	}

	// One bad chapter does not spoil the others.
	storeWant(t, d.parts(id, "/", list.Version, "/8").Body.String(), "fine")
}

// TestBookPartTooLarge: 32 MB is the most for one part, also when it is not packed.
func TestBookPartTooLarge(t *testing.T) {
	const most = 32 << 20
	sized := func(name string, size int) zipPart { return zipPart{name: name, data: strings.Repeat("ab", size/2)} }
	d := newDownloadTest(t, map[string]string{"large.epub": makeZip(t, bookParts(sized("fits.png", most), sized("more.png", most+2))...)})
	id := d.copied(t, "large.epub")
	version := decodeAnswer[partsAnswer](t, d.parts(id), 200).Version
	w := d.parts(id, "/", version, "/3")
	storeWant(t, []int{w.Code, w.Body.Len()}, []int{200, most})
	storeWant(t, crc32.ChecksumIEEE(w.Body.Bytes()), crc32.ChecksumIEEE([]byte(strings.Repeat("ab", most/2))))
	wantProblem(t, d.parts(id, "/", version, "/4"), 422, "book-too-large")
}

// TestBookPartsWhoAndWhen: only people who can see the book, and only while this very file is there.
func TestBookPartsWhoAndWhen(t *testing.T) {
	d := newDownloadTest(t, map[string]string{"A.epub": makeZip(t, bookParts()...)})
	id := d.copied(t, "A.epub")
	version := decodeAnswer[partsAnswer](t, d.parts(id), 200).Version
	address := "/api/v1/files/" + id + "/parts/" + version + "/0"
	wantProblem(t, d.send("GET", address, ""), 401, "sign-in-needed")
	wantProblem(t, d.parts("unknown"), 404, "not-found")

	// The storage can be off. The copy is enough.
	storeOK(t, os.Rename(d.in("filed"), d.in("away")))
	storeWant(t, d.get(address, d.bob).Code, 200)
	storeOK(t, os.Rename(d.in("away"), d.in("filed")))

	// Somebody deletes the copies. Then it is as before.
	storeOK(t, os.RemoveAll(d.dataDir+"/cache"))
	storeOK(t, os.RemoveAll(d.dataDir+"/blobs"))

	if w := d.get(address, d.bob); w.Code != 409 && w.Code != 200 {
		t.Errorf("without the copy = %d %s", w.Code, w.Body)
	}

	catalogExec(t, d.db, "UPDATE books SET hidden_at = ?", catalogTime)
	wantProblem(t, d.get(address, d.bob), 404, "not-found")
}

// TestBookPartsAtOnce: many phones at once get whole chapters, and nobody waits for ever.
func TestBookPartsAtOnce(t *testing.T) {
	text := strings.Repeat("All at once. ", 50_000)
	d := newDownloadTest(t, map[string]string{"A.epub": makeZip(t, bookParts(zipPart{name: "a.xhtml", data: text})...)})
	id := d.copied(t, "A.epub")
	address := "/api/v1/files/" + id + "/parts/" + decodeAnswer[partsAnswer](t, d.parts(id), 200).Version + "/3"
	good := make(chan bool, 40)

	for range cap(good) {
		go func() {
			w := d.get(address, d.bob)
			good <- w.Code == 200 && w.Body.String() == text
		}()
	}

	for range cap(good) {
		if !<-good {
			t.Error("a chapter did not arrive as it is")
		}
	}
}
