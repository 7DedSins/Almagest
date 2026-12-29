package tests

import (
	"archive/zip"
	"bytes"
	"compress/flate"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"math/rand"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/7DedSins/Almagest/server/internal/bookfile"
	"github.com/7DedSins/Almagest/server/internal/source"
)

// zipPart is one part of a ZIP file made by a test. With change, the ZIP can say something else about the part than what is true.
type zipPart struct {
	name   string
	data   string
	method uint16 // zip.Store is 0, so parts are not compressed unless a test says so.
	change func(*zip.FileHeader)
}

// deflated gives data as it is packed inside a ZIP file.
func deflated(t *testing.T, data string) string {
	t.Helper()
	var packed bytes.Buffer
	w, err := flate.NewWriter(&packed, flate.DefaultCompression)

	if err != nil {
		t.Fatal(err)
	}

	if _, err := io.WriteString(w, data); err != nil {
		t.Fatal(err)
	}

	if err := w.Close(); err != nil {
		t.Fatal(err)
	}

	return packed.String()
}

// makeZip builds a ZIP file. CreateRaw writes the header as it is, so also a false one.
func makeZip(t *testing.T, parts ...zipPart) string {
	t.Helper()
	var archive bytes.Buffer
	w := zip.NewWriter(&archive)

	for _, part := range parts {
		packed := part.data

		if part.method == zip.Deflate {
			packed = deflated(t, part.data)
		}

		header := &zip.FileHeader{
			Name: part.name, Method: part.method, CRC32: crc32.ChecksumIEEE([]byte(part.data)),
			CompressedSize64: uint64(len(packed)), UncompressedSize64: uint64(len(part.data)),
		}

		if part.change != nil {
			part.change(header)
		}

		out, err := w.CreateRaw(header)

		if err != nil {
			t.Fatal(err)
		}

		if _, err := io.WriteString(out, packed); err != nil {
			t.Fatal(err)
		}
	}

	if err := w.Close(); err != nil {
		t.Fatal(err)
	}

	return archive.String()
}

// repeatEntry gives a ZIP file with one real part and a table of contents that names it count times. All entries share the same bytes.
func repeatEntry(t *testing.T, part zipPart, count int) string {
	t.Helper()
	archive := makeZip(t, part)
	// The last 22 bytes are the end record. It says where the table of contents begins and how long it is.
	end := []byte(archive[len(archive)-22:])
	size := binary.LittleEndian.Uint32(end[12:])
	start := binary.LittleEndian.Uint32(end[16:])
	entry := archive[start : start+size]
	binary.LittleEndian.PutUint16(end[8:], uint16(count))
	binary.LittleEndian.PutUint16(end[10:], uint16(count))
	binary.LittleEndian.PutUint32(end[12:], size*uint32(count))

	return archive[:start] + strings.Repeat(entry, count) + string(end)
}

func openZip(t *testing.T, archive string, limits bookfile.Limits) (*bookfile.File, *bookfile.Zip, error) {
	t.Helper()
	file := openBook(t, t.Context(), fakeBook(archive), limits)
	z, err := file.Zip()

	if (z == nil) != (err != nil) {
		t.Errorf("Zip = %v and %v, want one of them", z, err)
	}

	return file, z, err
}

func mustZip(t *testing.T, archive string, limits bookfile.Limits) (*bookfile.File, *bookfile.Zip) {
	t.Helper()
	file, z, err := openZip(t, archive, limits)

	if err != nil {
		t.Fatalf("Zip = %v, want nil", err)
	}

	return file, z
}

// readPart also checks that an error never comes with half a part.
func readPart(t *testing.T, z *bookfile.Zip, name string, max int64) (string, error) {
	t.Helper()
	data, err := z.Read(name, max)

	if err != nil && data != nil {
		t.Errorf("Read(%q) gave %d bytes together with the error %v", name, len(data), err)
	}

	return string(data), err
}

func wantPart(t *testing.T, z *bookfile.Zip, name, want string) {
	t.Helper()
	got, err := readPart(t, z, name, 1<<30)

	if err != nil || got != want {
		t.Errorf("Read(%q) = %d bytes, %v, want %d right bytes", name, len(got), err, len(want))
	}
}

func TestZipReadsParts(t *testing.T) {
	text := strings.Repeat("It was a bright cold day. ", 5000)
	_, z := mustZip(t, makeZip(t,
		zipPart{name: "mimetype", data: "application/epub+zip"},
		zipPart{name: "OEBPS/"},
		zipPart{name: "OEBPS/b.xhtml", data: text, method: zip.Deflate},
		zipPart{name: "OEBPS/a.xhtml", data: "a"},
		zipPart{name: "empty.txt"},
	), bookfile.DefaultLimits())
	want := []string{"OEBPS/a.xhtml", "OEBPS/b.xhtml", "empty.txt", "mimetype"}
	names := z.Names()

	if !slices.Equal(names, want) {
		t.Errorf("Names = %q, want %q", names, want)
	}

	// The list belongs to the caller. Changing it must not change the next answer.
	names[0] = "changed"

	if again := z.Names(); !slices.Equal(again, want) {
		t.Errorf("Names after a change = %q, want %q", again, want)
	}

	wantPart(t, z, "mimetype", "application/epub+zip")
	wantPart(t, z, "OEBPS/b.xhtml", text)
	wantPart(t, z, "empty.txt", "")

	for _, name := range []string{"OEBPS/", "OEBPS", "oebps/a.xhtml", "", "nothing"} {
		_, err := readPart(t, z, name, 10)
		wantBookError(t, err, bookfile.ErrNoPart)
	}
}

// TestZipOrdinaryWriter reads what an ordinary program writes. Go's writer sets two switches in Flags: "the name is UTF-8" and "the sizes come after the
// data". Neither has anything to do with a password.
func TestZipOrdinaryWriter(t *testing.T) {
	var archive bytes.Buffer
	w := zip.NewWriter(&archive)

	for _, name := range []string{"cover.jpg", "Bücher/Dune.xhtml"} {
		out, err := w.Create(name)

		if err != nil {
			t.Fatal(err)
		}

		if _, err := io.WriteString(out, "text of "+name); err != nil {
			t.Fatal(err)
		}
	}

	if err := w.Close(); err != nil {
		t.Fatal(err)
	}

	_, z := mustZip(t, archive.String(), bookfile.DefaultLimits())
	wantPart(t, z, "cover.jpg", "text of cover.jpg")
	wantPart(t, z, "Bücher/Dune.xhtml", "text of Bücher/Dune.xhtml")
}

func TestZipOddNames(t *testing.T) {
	bad := []string{"../secret", "a/../b", "a/..", "..", "/etc/passwd", `a\b`, `..\b`, "C:/b", "c:b", "a\x00b", ""}
	good := []string{"a..b/c", "...", "..a", "1:b", "é:b", "[:b", "a/C:/b", "caf\xe9.xhtml", "./a", "a//b"}
	var parts []zipPart

	for _, name := range append(slices.Clone(bad), good...) {
		parts = append(parts, zipPart{name: name, data: "text of " + name})
	}

	// With this setting, Go's reader gives an error for such names. It must not make the good parts unreadable.
	for _, setting := range []string{"zipinsecurepath=1", "zipinsecurepath=0"} {
		t.Setenv("GODEBUG", setting)
		_, z := mustZip(t, makeZip(t, parts...), bookfile.DefaultLimits())
		slices.Sort(good)

		if got := z.Names(); !slices.Equal(got, good) {
			t.Errorf("Names with %s = %q, want %q", setting, got, good)
		}

		for _, name := range good {
			wantPart(t, z, name, "text of "+name)
		}

		for _, name := range bad {
			_, err := readPart(t, z, name, 100)
			wantBookError(t, err, bookfile.ErrNoPart)
		}
	}
}

func TestZipSameNameTwice(t *testing.T) {
	_, z := mustZip(t, makeZip(t, zipPart{name: "a", data: "first"}, zipPart{name: "b", data: "b"}, zipPart{name: "a", data: "second"}), bookfile.DefaultLimits())

	if got := z.Names(); !slices.Equal(got, []string{"a", "b"}) {
		t.Errorf("Names = %q, want a and b once", got)
	}

	wantPart(t, z, "a", "second")
}

func TestZipTooManyEntries(t *testing.T) {
	limits := bookfile.DefaultLimits()
	_, z := mustZip(t, repeatEntry(t, zipPart{name: "a", data: "a"}, 20_000), limits)
	wantPart(t, z, "a", "a")
	_, _, err := openZip(t, repeatEntry(t, zipPart{name: "a", data: "a"}, 20_001), limits)
	wantBookError(t, err, bookfile.ErrLimit)
}

// TestZipMillionEntries is a file of 47 MB that is only a table of contents. Go's own reader accepts it and uses 256 MB of memory.
func TestZipMillionEntries(t *testing.T) {
	archive := repeatEntry(t, zipPart{name: "a", data: "a"}, 1_000_000)
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	start := time.Now()
	file, _, err := openZip(t, archive, bookfile.DefaultLimits())
	runtime.ReadMemStats(&after)
	wantBookError(t, err, bookfile.ErrLimit)

	// 4 MB are 4,194,304 bytes. The last block of the file, up to 128 KB, comes on top.
	if got := file.Usage().Bytes; got > 4<<20+128<<10 {
		t.Errorf("read %d bytes before the refusal, want about 4 MB", got)
	}

	// The race detector and other tests use memory too, so this is not exact.
	if used := (after.TotalAlloc - before.TotalAlloc) >> 20; used > 60 {
		t.Errorf("used %d MB of memory, want less than 60", used)
	}

	if took := time.Since(start); took > 5*time.Second {
		t.Errorf("the refusal took %v", took)
	}
}

// sparseFile is a large file that has only zeros in front of its last bytes. Such a file needs almost no place on a disk.
type sparseFile struct {
	*memorySourceFile
	size int64
	tail string
}

func (f *sparseFile) Size() int64 { return f.size }

func (f *sparseFile) ReadAt(p []byte, off int64) (int, error) {
	clear(p)
	start := f.size - int64(len(f.tail))

	// With the tail at 1000 and p for 900 to 1100, p[100:] gets the first bytes of the tail.
	if end := off + int64(len(p)); end > start {
		copy(p[max(0, start-off):], f.tail[max(0, off-start):])
	}

	return len(p), nil
}

type sparseSource struct {
	*memorySource
	file *sparseFile
}

func (s *sparseSource) Open(ctx context.Context, name string) (source.File, error) {
	file, err := s.memorySource.Open(ctx, name)

	if err != nil {
		return nil, err
	}

	s.file.memorySourceFile = file.(*memorySourceFile)
	return s.file, nil
}

// TestZipClaimsManyParts has a file that only says that it has 19 million parts. Go's reader believes such a number when the file is large enough,
// and makes room for all of them at once: 152 MB here, and more for a larger file.
func TestZipClaimsManyParts(t *testing.T) {
	const size, count = 600 << 20, 19_000_000
	little := binary.LittleEndian
	// The end of a ZIP with more than 65,535 parts has three records: the large end, the place of the large end, and the old end.
	large := little.AppendUint64([]byte("PK\x06\x06"), 44)
	large = append(large, make([]byte, 12)...)
	// The first number is for one disk of several, from the time of floppy disks. The second one counts.
	large = little.AppendUint64(large, 1)
	large = little.AppendUint64(large, count)
	large = little.AppendUint64(large, 46)
	large = little.AppendUint64(large, 0)
	place := little.AppendUint32([]byte("PK\x06\x07"), 0)
	place = little.AppendUint64(place, size-56-20-22)
	place = little.AppendUint32(place, 1)
	end := append([]byte("PK\x05\x06\x00\x00\x00\x00"), bytes.Repeat([]byte{0xff}, 12)...)
	end = append(end, 0, 0)
	src := &sparseSource{memorySource: fakeBook("a").memorySource, file: &sparseFile{size: size, tail: string(large) + string(place) + string(end)}}
	file, err := bookfile.Open(t.Context(), src, "book", "v1", bookfile.DefaultLimits())

	if err != nil {
		t.Fatal(err)
	}

	defer file.Close()
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	_, err = file.Zip()
	runtime.ReadMemStats(&after)
	wantBookError(t, err, bookfile.ErrLimit)

	if used := (after.TotalAlloc - before.TotalAlloc) >> 20; used > 10 {
		t.Errorf("used %d MB of memory, want less than 10", used)
	}
}

// TestZipLargeKind reads a ZIP of the large kind. Go writes one when there are more than 65,534 parts.
func TestZipLargeKind(t *testing.T) {
	parts := make([]zipPart, 65_535)

	for i := range parts {
		parts[i] = zipPart{name: "a", data: "a"}
	}

	archive := makeZip(t, parts...)

	if !strings.Contains(archive[len(archive)-200:], "PK\x06\x06") {
		t.Fatal("this is not a ZIP of the large kind, so the test says nothing")
	}

	limits := bookfile.DefaultLimits()
	limits.Entries = len(parts)
	_, z := mustZip(t, archive, limits)
	wantPart(t, z, "a", "a")
	limits.Entries--
	_, _, err := openZip(t, archive, limits)
	wantBookError(t, err, bookfile.ErrLimit)
}

func TestZipDirectoryLimit(t *testing.T) {
	limits := bookfile.DefaultLimits()
	limits.Directory = 100_000
	big := strings.Repeat("0123456789", 50_000)
	// The small table of contents is allowed, and the limit does not count for the part behind it.
	_, z := mustZip(t, makeZip(t, zipPart{name: "big", data: big}), limits)
	wantPart(t, z, "big", big)
	// 3,000 entries of 47 bytes are 141,000 bytes.
	_, _, err := openZip(t, repeatEntry(t, zipPart{name: "a", data: "a"}, 3000), limits)
	wantBookError(t, err, bookfile.ErrLimit)
}

func TestZipUnpackedLimit(t *testing.T) {
	limits := bookfile.DefaultLimits()
	limits.Unpacked = 1000
	says := func(size uint64) zipPart {
		return zipPart{name: "a", data: "a", change: func(h *zip.FileHeader) { h.UncompressedSize64 = size }}
	}

	if _, _, err := openZip(t, repeatEntry(t, says(100), 10), limits); err != nil {
		t.Errorf("exactly 1,000 bytes: %v, want nil", err)
	}

	// All these entries share the same few bytes. The whole file is tiny.
	_, _, err := openZip(t, repeatEntry(t, says(100), 11), limits)
	wantBookError(t, err, bookfile.ErrLimit)
	_, _, err = openZip(t, repeatEntry(t, says(91), 11), limits)
	wantBookError(t, err, bookfile.ErrLimit)
	// Two times 2^63 is 2^64, which is 0 in a number with 64 bits.
	_, _, err = openZip(t, makeZip(t, says(1<<63), says(1<<63)), bookfile.DefaultLimits())
	wantBookError(t, err, bookfile.ErrLimit)
	_, _, err = openZip(t, makeZip(t, says(1000), says(1<<64-1000)), bookfile.DefaultLimits())
	wantBookError(t, err, bookfile.ErrLimit)
}

// TestZipRefusesBeforeReading checks the reasons and their order, and that the storage is spared.
func TestZipRefusesBeforeReading(t *testing.T) {
	limits := bookfile.DefaultLimits()
	limits.Part = 1000
	limits.Ratio = 200
	limits.RatioFrom = 100
	// Each part lies far from the end of the file, so reading it would need another question.
	filler := zipPart{name: "filler", data: strings.Repeat("x", 200_000), change: func(h *zip.FileHeader) { h.UncompressedSize64 = 1 }}
	says := func(name string, method uint16, flags uint16, packed, unpacked uint64) zipPart {
		return zipPart{name: name, data: strings.Repeat("x", 50), change: func(h *zip.FileHeader) {
			h.Method, h.Flags, h.CompressedSize64, h.UncompressedSize64 = method, flags, packed, unpacked
		}}
	}

	archive := makeZip(t,
		says("password", 99, 1, 50, 5000),
		says("method", 12, 0, 50, 5000),
		says("large", zip.Deflate, 0, 50, 1001),
		says("larger than max", zip.Deflate, 0, 50, 501),
		says("ratio", zip.Deflate, 0, 2, 401),
		says("ratio of nothing", zip.Deflate, 0, 0, 101),
		filler,
	)
	cases := []struct {
		name string
		max  int64
		want error
	}{
		{"password", 10, bookfile.ErrProtected},
		{"method", 10, bookfile.ErrUnsupported},
		{"large", 100_000, bookfile.ErrLimit},
		{"larger than max", 500, bookfile.ErrLimit},
		{"ratio", 1000, bookfile.ErrLimit},
		{"ratio of nothing", 1000, bookfile.ErrLimit},
		{"not there", 1000, bookfile.ErrNoPart},
	}

	file, z := mustZip(t, archive, limits)
	before := file.Usage()

	for _, c := range cases {
		_, err := readPart(t, z, c.name, c.max)
		wantBookError(t, err, c.want)
	}

	var bookError *bookfile.BookError
	_, err := readPart(t, z, "filler", 0)

	if err == nil || errors.As(err, &bookError) {
		t.Errorf("Read with max 0 = %v, want an ordinary error, because the caller made the mistake", err)
	}

	if after := file.Usage(); after != before {
		t.Errorf("Usage went from %+v to %+v, want no question", before, after)
	}
}

func TestZipSizesAtTheBorder(t *testing.T) {
	const mib = 1 << 20
	zeros := strings.Repeat("\x00", mib+1)
	_, z := mustZip(t, makeZip(t,
		// A megabyte of zeros is packed about 1,000 times smaller. Up to this size, that is allowed.
		zipPart{name: "small", data: zeros[:mib], method: zip.Deflate},
		zipPart{name: "bomb", data: zeros, method: zip.Deflate},
		// Not packed at all, so the ratio is 1.
		zipPart{name: "stored", data: zeros},
		// It says that it takes 2^62 packed bytes. 200 times that is too large for 64 bits.
		zipPart{name: "odd", data: zeros, method: zip.Deflate, change: func(h *zip.FileHeader) { h.CompressedSize64 = 1 << 62 }},
	), bookfile.DefaultLimits())
	wantPart(t, z, "small", zeros[:mib])
	wantPart(t, z, "stored", zeros)
	wantPart(t, z, "odd", zeros)
	_, err := readPart(t, z, "bomb", 1<<30)
	wantBookError(t, err, bookfile.ErrLimit)
	// Exactly max is allowed.
	got, err := readPart(t, z, "small", mib)

	if err != nil || len(got) != mib {
		t.Errorf("a part of exactly max = %d bytes, %v, want all", len(got), err)
	}

	_, err = readPart(t, z, "small", mib-1)
	wantBookError(t, err, bookfile.ErrLimit)

	// 400 bytes from 2 are exactly 200 to 1 and pass the check. The bytes inside are nonsense, and that is then the reason.
	limits := bookfile.DefaultLimits()
	limits.RatioFrom = 100
	_, z = mustZip(t, makeZip(t, zipPart{name: "a", data: "\xff\xff", change: func(h *zip.FileHeader) {
		h.Method, h.UncompressedSize64 = zip.Deflate, 400
	}}), limits)
	_, err = readPart(t, z, "a", 1000)
	wantBookError(t, err, bookfile.ErrBroken)
}

// TestZipLies has parts that say something false about themselves.
func TestZipLies(t *testing.T) {
	const large = 64 << 20
	_, z := mustZip(t, makeZip(t,
		zipPart{name: "bomb", data: strings.Repeat("\x00", large), method: zip.Deflate, change: func(h *zip.FileHeader) { h.UncompressedSize64 = 1000 }},
		zipPart{name: "longer", data: "short", change: func(h *zip.FileHeader) { h.UncompressedSize64 = 6 }},
		zipPart{name: "shorter", data: "short", change: func(h *zip.FileHeader) { h.UncompressedSize64 = 4 }},
		zipPart{name: "checksum", data: "text", change: func(h *zip.FileHeader) { h.CRC32++ }},
		zipPart{name: "nonsense", data: "\xff\xff\xff\xff", change: func(h *zip.FileHeader) { h.Method = zip.Deflate }},
		zipPart{name: "good", data: "good"},
	), bookfile.DefaultLimits())
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)

	for _, name := range []string{"bomb", "longer", "shorter", "checksum", "nonsense"} {
		_, err := readPart(t, z, name, 1<<30)
		wantBookError(t, err, bookfile.ErrBroken)

		if err != nil && !strings.Contains(err.Error(), `"`+name+`"`) {
			t.Errorf("the error %q does not name the part %q", err, name)
		}
	}

	runtime.ReadMemStats(&after)

	if used := (after.TotalAlloc - before.TotalAlloc) >> 20; used > 10 {
		t.Errorf("five false parts used %d MB, want less than 10", used)
	}

	_, err := readPart(t, z, "checksum", 10)

	if err == nil || !strings.Contains(err.Error(), "its checksum is wrong") {
		t.Errorf("the error of a wrong checksum is %q", err)
	}

	// One broken part does not spoil the others.
	wantPart(t, z, "good", "good")
}

func TestZipIsNoZip(t *testing.T) {
	whole := makeZip(t, zipPart{name: "a", data: strings.Repeat("0123456789", 100)}, zipPart{name: "b", data: "b"})

	for name, content := range map[string]string{
		"empty": "", "text": "not a zip", "web page": "<html>" + strings.Repeat("x", 100_000), "zeros": strings.Repeat("\x00", 5000),
		"cut in half": whole[:len(whole)/2], "last byte is gone": whole[:len(whole)-1], "only the end": whole[len(whole)-22:],
	} {
		_, _, err := openZip(t, content, bookfile.DefaultLimits())
		var bookError *bookfile.BookError

		if !errors.As(err, &bookError) || !errors.Is(err, bookfile.ErrBroken) {
			t.Errorf("%s: error = %v, want a BookError of the kind ErrBroken", name, err)
		}
	}
}

// TestZipDamagedAnywhere changes one byte after the other. Whatever happens, the program goes on and only the book is blamed.
func TestZipDamagedAnywhere(t *testing.T) {
	whole := makeZip(t,
		zipPart{name: "mimetype", data: "application/epub+zip"},
		zipPart{name: "a.xhtml", data: strings.Repeat("text ", 100), method: zip.Deflate},
	)
	random := rand.New(rand.NewSource(1))
	broken := 0

	for i := range len(whole) {
		damaged := []byte(whole)
		damaged[i] ^= byte(1 + random.Intn(255))
		file, z, err := openZip(t, string(damaged), bookfile.DefaultLimits())

		if err == nil {
			for _, name := range z.Names() {
				if _, partErr := readPart(t, z, name, 1<<20); partErr != nil {
					err = partErr
				}
			}
		}

		var bookError *bookfile.BookError

		if err != nil && !errors.As(err, &bookError) {
			t.Errorf("byte %d changed: %v is not a BookError", i, err)
		}

		if err != nil {
			broken++
		}

		file.Close()
	}

	if broken < len(whole)/4 {
		t.Errorf("only %d of %d changes were noticed, so this test looks at too little", broken, len(whole))
	}
}

// testBook is an EPUB as a reader of titles sees it: a small text at the start, the package document and the cover near the end.
func testBook(t *testing.T, chapters int) (archive, document, cover string) {
	t.Helper()
	random := rand.New(rand.NewSource(1))
	bytesOf := func(count int) string {
		data := make([]byte, count)
		random.Read(data)

		return string(data)
	}

	document, cover = bytesOf(20_000), bytesOf(300_000)
	parts := []zipPart{{name: "mimetype", data: "application/epub+zip"}, {name: "META-INF/container.xml", data: "<container/>"}}

	for i := range chapters {
		parts = append(parts, zipPart{name: fmt.Sprintf("OEBPS/text/chapter-%04d.xhtml", i), data: bytesOf(8000)})
	}

	parts = append(parts, zipPart{name: "cover.jpg", data: cover}, zipPart{name: "content.opf", data: document})

	return makeZip(t, parts...), document, cover
}

// TestZipFewQuestions guards the reason for the blocks. Without them, the first book needs 52 questions and the second one 106.
func TestZipFewQuestions(t *testing.T) {
	for _, c := range []struct{ chapters, questions int }{{40, 8}, {3000, 13}} {
		archive, document, cover := testBook(t, c.chapters)
		file, z := mustZip(t, archive, bookfile.DefaultLimits())
		wantPart(t, z, "META-INF/container.xml", "<container/>")
		wantPart(t, z, "content.opf", document)
		wantPart(t, z, "cover.jpg", cover)
		usage := file.Usage()
		t.Logf("%d chapters, %d KB: %d questions, %d KB", c.chapters, len(archive)>>10, usage.Questions, usage.Bytes>>10)

		if usage.Questions > c.questions || usage.Bytes > 1<<20 {
			t.Errorf("a book with %d chapters needed %+v, want at most %d questions and 1 MB", c.chapters, usage, c.questions)
		}
	}
}

// TestZipStorageFailsAnywhere lets the storage fail at the first question, then at the second one, and so on. The book is never blamed.
func TestZipStorageFailsAnywhere(t *testing.T) {
	archive, _, _ := testBook(t, 40)
	limits := bookfile.DefaultLimits()
	// Small blocks give more places where it can fail.
	limits.Block = 5000
	broken := errors.New("input/output error")
	read := func(fake *fakeSource) (int, error) {
		file := openBook(t, t.Context(), fake, limits)
		z, err := file.Zip()

		for _, name := range []string{"META-INF/container.xml", "content.opf", "cover.jpg"} {
			if err == nil {
				_, err = z.Read(name, 1<<20)
			}
		}

		return file.Usage().Questions, err
	}

	questions, err := read(fakeBook(archive))

	if err != nil || questions < 50 {
		t.Fatalf("the good book needed %d questions and gave %v", questions, err)
	}

	for good := range questions {
		fake := fakeBook(archive)
		// good answers, and then nothing but errors.
		plans := append(make([]fakePlan, good), fakePlan{err: broken, remaining: -1})
		fake.setSequence("ReadAt", plans...)
		asked, err := read(fake)
		wantNoBlame(t, err, broken)

		if asked != good+1 {
			t.Errorf("after the error at question %d, %d questions were asked, want no more", good+1, asked)
		}
	}
}

// TestZipReadLimitInsidePart checks that the reason stays the same when the limit is reached in the middle of a part.
func TestZipReadLimitInsidePart(t *testing.T) {
	archive, _, _ := testBook(t, 40)
	limits := bookfile.DefaultLimits()
	limits.Read = 200_000
	_, z := mustZip(t, archive, limits)
	_, err := readPart(t, z, "cover.jpg", 1<<20)
	wantBookError(t, err, bookfile.ErrLimit)
}

func TestZipAfterClose(t *testing.T) {
	file, z := mustZip(t, makeZip(t, zipPart{name: "a", data: "a"}), bookfile.DefaultLimits())

	if err := file.Close(); err != nil {
		t.Fatal(err)
	}

	_, err := z.Read("a", 10)
	var bookError *bookfile.BookError

	if err == nil || errors.As(err, &bookError) {
		t.Errorf("Read after Close = %v, want an error that does not blame the book", err)
	}

	if _, err := file.Zip(); err == nil || errors.As(err, &bookError) {
		t.Errorf("Zip after Close = %v, want an error that does not blame the book", err)
	}
}

func TestBookErrorText(t *testing.T) {
	// The name of a part comes from a stranger. "\x1b[2J" would clear the screen of a terminal.
	_, z := mustZip(t, makeZip(t, zipPart{name: "a", data: "a"}), bookfile.DefaultLimits())
	_, err := readPart(t, z, "\x1b[2J", 10)
	wantBookError(t, err, bookfile.ErrNoPart)

	if text := fmt.Sprint(err); strings.Contains(text, "\x1b") || !strings.Contains(text, `\x1b[2J`) {
		t.Errorf("the error text is %q, want the control code written out", text)
	}

	text := (&bookfile.BookError{Kind: bookfile.ErrBroken, Detail: "no end"}).Error()

	if strings.Contains(text, `""`) || !strings.Contains(text, "no end") || !strings.Contains(text, bookfile.ErrBroken.Error()) {
		t.Errorf("the error text without a part is %q", text)
	}
}
