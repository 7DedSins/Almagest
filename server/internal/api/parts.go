package api

import (
	"bytes"
	"compress/gzip"
	"errors"
	"fmt"
	"net/http"
	"path"
	"strconv"
	"strings"
	"sync"

	"github.com/7DedSins/Almagest/server/internal/bookfile"
	"github.com/7DedSins/Almagest/server/internal/meta"
)

// maxBookPart is 32 MB after unpacking. The other bookfile limits still apply.
const maxBookPart = 32 << 20

// smallBookPart is 2 MB. Nearly all chapters and pictures are smaller.
const smallBookPart = 2 << 20

// getParts serves the ZIP index and the individual parts, including HEAD.
func (s *Server) getParts(w http.ResponseWriter, r *http.Request) {
	file, ok := s.downloadFile(w, r)

	if !ok {
		return
	}

	if file.Format != "EPUB" && file.Format != "KEPUB" {
		s.answerBookError(w, r, file.ID, bookfile.ErrUnsupported)
		return
	}

	ctx := r.Context()

	select {
	case s.partSlots <- struct{}{}:
	case <-ctx.Done():
		return
	}

	// release gives the slot back. sync.OnceFunc makes the second call do nothing.
	release := sync.OnceFunc(func() { <-s.partSlots })
	defer release()
	limits := bookfile.DefaultLimits()
	book, sha, err := s.options.Copies.OpenBook(ctx, file.File, limits)

	if err != nil {
		s.answerBookError(w, r, file.ID, err)
		return
	}

	defer book.Close()
	version := sha[:32]
	requestedVersion := r.PathValue("version")

	if requestedVersion != "" && requestedVersion != version {
		writeProblem(w, fileChanged)
		return
	}

	z, err := book.Zip()

	if err == nil {
		err = meta.CheckProtection(z, limits)
	}

	if err != nil {
		s.answerBookError(w, r, file.ID, err)
		return
	}

	if requestedVersion == "" {
		writeJSON(w, http.StatusOK, "application/json", struct {
			Version string          `json:"version"`
			Parts   []bookfile.Part `json:"parts"`
		}{Version: version, Parts: z.Parts()})
		return
	}

	number, ok := partNumber(r.PathValue("number"))

	if !ok {
		writeProblem(w, notFound)
		return
	}

	data, name, err := z.ReadPart(number, maxBookPart)

	if err != nil {
		s.answerBookError(w, r, file.ID, err)
		return
	}

	// Sending to a slow phone can take minutes. A chapter must not keep the next reader waiting that long, so only a large part keeps its slot until it is sent.
	if len(data) <= smallBookPart {
		release()
	}

	writeBookPart(w, r, name, data)
}

func partNumber(text string) (int, bool) {
	if text == "" || (len(text) > 1 && text[0] == '0') {
		return 0, false
	}

	for _, digit := range text {
		if digit < '0' || digit > '9' {
			return 0, false
		}
	}

	number, err := strconv.Atoi(text)
	return number, err == nil
}

func (s *Server) answerBookError(w http.ResponseWriter, r *http.Request, fileID string, err error) {
	if r.Context().Err() != nil {
		return
	}

	p := bookProblem(err)

	if p == internalProblem {
		// A disk error can include its path. Only the known kind goes into the log.
		kind := "unexpected error"

		switch {
		case errors.Is(err, bookfile.ErrTooSlow):
			kind = bookfile.ErrTooSlow.Error()
		case errors.Is(err, bookfile.ErrReplaced):
			kind = bookfile.ErrReplaced.Error()
		}

		s.fail(w, r, "book parts failed", fmt.Errorf("file %s: %s", fileID, kind))
		return
	}

	if p.Status == http.StatusUnprocessableEntity {
		s.options.Logger.Warn("book parts refused", "file_id", fileID, "kind", p.Type)
	}

	writeProblem(w, p)
}

func writeBookPart(w http.ResponseWriter, r *http.Request, name string, data []byte) {
	header := w.Header()

	if len(data) >= 1024 && partCanCompress(name) {
		header.Add("Vary", "Accept-Encoding")

		if partAcceptsGzip(r.Header.Values("Accept-Encoding")) {
			// The body is entirely bytes chosen by the book's creator. No credentials or other server secrets
			// are mixed with those bytes, so compression cannot reveal them through the response length.
			var packed bytes.Buffer
			writer, _ := gzip.NewWriterLevel(&packed, 5)
			writer.Write(data)
			writer.Close()
			data = packed.Bytes()
			header.Set("Content-Encoding", "gzip")
		}
	}

	header.Set("Content-Type", "application/octet-stream")
	header.Set("X-Content-Type-Options", "nosniff")
	// Add sandbox and keep the base, form and frame restrictions of httpx.SecureHeaders in the same policy.
	header.Set("Content-Security-Policy", "sandbox; default-src 'none'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'")
	header.Set("Content-Disposition", "attachment")
	header.Set("Cross-Origin-Resource-Policy", "same-origin")
	header.Set("Cache-Control", "private, no-store")
	header.Set("Content-Length", strconv.Itoa(len(data)))
	w.WriteHeader(http.StatusOK)

	if r.Method != http.MethodHead {
		w.Write(data)
	}
}

func partCanCompress(name string) bool {
	switch strings.ToLower(path.Ext(name)) {
	case ".xhtml", ".html", ".htm", ".xml", ".opf", ".ncx", ".css", ".svg":
		return true
	}

	return false
}

func partAcceptsGzip(values []string) bool {
	for _, value := range values {
		for _, entry := range strings.Split(value, ",") {
			coding, weight, hasWeight := strings.Cut(entry, ";")

			if !strings.EqualFold(strings.TrimSpace(coding), "gzip") {
				continue
			}

			if !hasWeight {
				return true
			}

			name, number, ok := strings.Cut(weight, "=")
			q, err := strconv.ParseFloat(strings.TrimSpace(number), 64)

			if ok && strings.EqualFold(strings.TrimSpace(name), "q") && err == nil && q > 0 && q <= 1 {
				return true
			}
		}
	}

	return false
}
