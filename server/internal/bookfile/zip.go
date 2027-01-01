package bookfile

import (
	"archive/zip"
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
)

// Zip is the table of contents of a ZIP file. Nothing is ever unpacked to the disk: Read gives one part in memory.
type Zip struct {
	file  *File
	parts map[string]*zip.File // By name, for example "OEBPS/content.opf".
	files []*zip.File          // In ZIP order, without folders.
}

// directoryReader stands between Go's ZIP reader and the File. Go's reader has no limit: from a file of 47 MB that is only a table of
// contents, it makes a list of a million entries in 256 MB of memory.
type directoryReader struct {
	file    *File
	opening bool   // True only while the table of contents is read. The parts are read through the same reader later.
	left    int64  // Bytes that opening may still ask for.
	refused string // Why opening was stopped, for people. "" when it was not.
}

func (r *directoryReader) ReadAt(p []byte, off int64) (int, error) {
	if !r.opening {
		return r.file.ReadAt(p, off)
	}

	r.left -= int64(len(p))

	if r.left < 0 {
		r.refused = fmt.Sprintf("its table of contents has more than %d bytes", r.file.limits.Directory)
		return 0, ErrLimit
	}

	n, err := r.file.ReadAt(p, off)

	if claimedParts(p[:n]) > uint64(r.file.limits.Entries) {
		r.refused = fmt.Sprintf("it says that it has more than %d parts", r.file.limits.Entries)
		return 0, ErrLimit
	}

	return n, err
}

// claimedParts gives the number of parts when p is the end record of a large ZIP, and 0 for everything else. In a large file, Go's reader believes
// this number and makes room for all parts at once: 145 MB of memory for 19 million parts that do not exist. A small ZIP has another end record,
// where the number is never above 65,535.
func claimedParts(p []byte) uint64 {
	// The record begins with the letters PK and the bytes 6 and 6. Bytes 32 to 39 hold the number, the smallest digit first.
	if len(p) < 40 || !bytes.HasPrefix(p, []byte("PK\x06\x06")) {
		return 0
	}

	return binary.LittleEndian.Uint64(p[32:])
}

// Zip opens the file as a ZIP. The Zip works until the File is closed.
func (f *File) Zip() (*Zip, error) {
	reader := &directoryReader{file: f, opening: true, left: f.limits.Directory}
	archive, err := zip.NewReader(reader, f.size)
	reader.opening = false

	// This comes before err. NewReader turns some errors of the storage into "not a valid zip file", and ignores others.
	if failure := f.readFailure(); failure != nil {
		return nil, failure
	}

	if reader.refused != "" {
		return nil, &BookError{Kind: ErrLimit, Detail: reader.refused}
	}

	// ErrInsecurePath is about names such as "../secret". archive is there in spite of it, and safeName looks at the names below.
	if err != nil && !errors.Is(err, zip.ErrInsecurePath) {
		return nil, &BookError{Kind: ErrBroken, Detail: "it is not a complete ZIP file"}
	}

	if len(archive.File) > f.limits.Entries {
		return nil, &BookError{Kind: ErrLimit, Detail: fmt.Sprintf("it has more than %d parts", f.limits.Entries)}
	}

	z := &Zip{file: f, parts: make(map[string]*zip.File)}
	left := uint64(f.limits.Unpacked)

	for _, entry := range archive.File {
		// The size is only what the file says about itself. Two sizes of 2^63 add up to 2^64, and that is 0 in 64 bits. Counting down
		// cannot go wrong in this way.
		if entry.UncompressedSize64 > left {
			return nil, &BookError{Kind: ErrLimit, Detail: fmt.Sprintf("unpacked, it has more than %d bytes", f.limits.Unpacked)}
		}

		left -= entry.UncompressedSize64

		if !entry.FileInfo().IsDir() {
			z.files = append(z.files, entry)
		}

		if safeName(entry.Name) {
			// When a name is there twice, the later entry replaces the first one, as in most programs.
			z.parts[entry.Name] = entry
		}
	}

	return z, nil
}

// safeName tells whether a name can belong to a part of a book. The others are left out, and the rest of the book stays readable.
func safeName(name string) bool {
	// "images/" is a folder. "/etc/passwd", "..\secret" and a name with a zero byte are never part of a good book.
	if name == "" || name[0] == '/' || strings.HasSuffix(name, "/") || strings.ContainsAny(name, "\\\x00") {
		return false
	}

	// "C:book" means drive C on Windows. |0x20 turns a capital letter into a small one: 'C' is 0x43 and 'c' is 0x63.
	if letter := name[0] | 0x20; len(name) > 1 && name[1] == ':' && 'a' <= letter && letter <= 'z' {
		return false
	}

	// "text/../../secret" has the element "..". "a..b" is an ordinary name.
	return !slices.Contains(strings.Split(name, "/"), "..")
}

// Names gives the names of all parts, sorted and without folders.
func (z *Zip) Names() []string {
	names := make([]string, 0, len(z.parts))

	for name := range z.parts {
		names = append(names, name)
	}

	slices.Sort(names)
	return names
}

// Find gives the exact name, or the only name that matches without regard to capitals.
func (z *Zip) Find(name string) (string, bool) {
	if z.parts[name] != nil {
		return name, true
	}

	var match string

	for part := range z.parts {
		if !strings.EqualFold(part, name) {
			continue
		}

		if match != "" {
			return "", false
		}

		match = part
	}

	return match, match != ""
}

// Read gives one whole part. The caller says with max how many bytes it can use. An error never comes with half a part.
func (z *Zip) Read(name string, max int64) ([]byte, error) {
	return z.read(z.parts[name], name, max)
}

// Part is a ZIP entry's name and claimed unpacked size.
type Part struct {
	Name string `json:"name"`
	Size uint64 `json:"size"`
}

// Parts lists every file in ZIP order, even when two entries have the same name.
func (z *Zip) Parts() []Part {
	parts := make([]Part, len(z.files))

	for i, entry := range z.files {
		parts[i] = Part{Name: entry.Name, Size: entry.UncompressedSize64}
	}

	return parts
}

// ReadPart reads the entry at number in Parts. Names are never used to open a disk file.
func (z *Zip) ReadPart(number int, max int64) ([]byte, string, error) {
	if number < 0 || number >= len(z.files) {
		return nil, "", &BookError{Kind: ErrNoPart, Detail: "the ZIP file has no such part"}
	}

	entry := z.files[number]
	data, err := z.read(entry, entry.Name, max)
	return data, entry.Name, err
}

func (z *Zip) read(entry *zip.File, name string, max int64) ([]byte, error) {
	if max < 1 {
		return nil, errors.New("reading a part needs a limit of at least 1 byte")
	}

	if entry == nil {
		return nil, &BookError{Kind: ErrNoPart, Part: name, Detail: "the ZIP file has no such part"}
	}

	// All these checks need only the table of contents, so the storage is not asked for a part that is refused.
	if err := z.checkEntry(entry, min(max, z.file.limits.Part)); err != nil {
		return nil, err
	}

	opened, err := entry.Open()

	if err != nil {
		return nil, z.partError(name, err)
	}

	defer opened.Close()
	// The part may be larger than it says. Go's reader stops with ErrFormat as soon as more bytes come out. At the end it compares the checksum.
	data, err := io.ReadAll(opened)

	// The unpacker can finish even when its last read returned a storage error.
	if failure := z.file.readFailure(); failure != nil {
		return nil, failure
	}

	if err != nil {
		return nil, z.partError(name, err)
	}

	return data, nil
}

// checkEntry refuses a part that cannot be read or that is too large. limit is the largest size after unpacking.
func (z *Zip) checkEntry(entry *zip.File, limit int64) error {
	size, packed, ratio := entry.UncompressedSize64, entry.CompressedSize64, uint64(z.file.limits.Ratio)

	switch {
	// Flags is a row of switches. The first one, bit 0, says that there is a password.
	case entry.Flags&1 != 0:
		return &BookError{Kind: ErrProtected, Part: entry.Name, Detail: "it has a password"}
	case entry.Method != zip.Store && entry.Method != zip.Deflate:
		return &BookError{Kind: ErrUnsupported, Part: entry.Name, Detail: fmt.Sprintf("compression method %d", entry.Method)}
	case size > uint64(limit):
		return &BookError{Kind: ErrLimit, Part: entry.Name, Detail: fmt.Sprintf("unpacked, it has more than %d bytes", limit)}
	// 400 bytes from 2 are exactly 200 to 1 and allowed: 399/200 is 1, and that is less than 2. 401 bytes give 400/200 = 2 and are refused.
	// packed*200 would be shorter, but it can become too large for 64 bits.
	case size > uint64(z.file.limits.RatioFrom) && (size-1)/ratio >= packed:
		return &BookError{Kind: ErrLimit, Part: entry.Name, Detail: fmt.Sprintf("unpacked, it is more than %d times as large", ratio)}
	}

	return nil
}

// partError finds out who is to blame when a part cannot be read.
func (z *Zip) partError(name string, err error) error {
	// The File remembers when the storage failed. Only without that, it is the book.
	if failure := z.file.readFailure(); failure != nil {
		return failure
	}

	if errors.Is(err, zip.ErrChecksum) {
		return &BookError{Kind: ErrBroken, Part: name, Detail: "its checksum is wrong"}
	}

	return &BookError{Kind: ErrBroken, Part: name, Detail: "it cannot be unpacked"}
}
