package webdist

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"io/fs"
	"net/http"
	"path"
	"slices"
	"strconv"
	"strings"
)

// webFile is what the server knows about one file of the web build.
type webFile struct {
	// tag is a fingerprint of the content, for example "3f1c...". A browser sends it back and asks whether its copy is still the newest one.
	tag string
	// packed is the file as gzip, or nil when that would not help.
	packed []byte
}

// packedTypes are texts. Fonts and pictures are packed already.
var packedTypes = []string{".html", ".js", ".css", ".svg", ".json", ".txt"}

// packFiles reads the web build once at the start, about 700 KB, and packs it in memory. That takes some milliseconds and saves two thirds of every first visit.
func packFiles(files fs.FS) (map[string]webFile, error) {
	copies := make(map[string]webFile)
	err := fs.WalkDir(files, ".", func(name string, entry fs.DirEntry, err error) error {
		if err != nil || !entry.Type().IsRegular() {
			return err
		}

		data, err := fs.ReadFile(files, name)

		if err != nil {
			return err
		}

		sum := sha256.Sum256(data)
		file := webFile{tag: hex.EncodeToString(sum[:16])}

		// Everything below about 1 KB fits into one network packet anyway.
		if len(data) > 1024 && slices.Contains(packedTypes, path.Ext(name)) {
			file.packed = pack(data)
		}

		copies[name] = file

		return nil
	})

	return copies, err
}

func pack(data []byte) []byte {
	var packed bytes.Buffer
	// The level is a fixed good number, and writing to memory cannot fail.
	w, _ := gzip.NewWriterLevel(&packed, gzip.BestCompression)
	w.Write(data)
	w.Close()

	return packed.Bytes()
}

// acceptsGzip reads a header such as "gzip, deflate, br;q=0.5". A number q of 0 means "not this one".
func acceptsGzip(r *http.Request) bool {
	for _, entry := range strings.Split(r.Header.Get("Accept-Encoding"), ",") {
		name, options, _ := strings.Cut(entry, ";")

		if !strings.EqualFold(strings.TrimSpace(name), "gzip") {
			continue
		}

		weight, found := strings.CutPrefix(strings.ReplaceAll(options, " ", ""), "q=")
		q, err := strconv.ParseFloat(weight, 64)

		return !found || err == nil && q > 0
	}

	return false
}
