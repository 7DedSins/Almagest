package api

import (
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/7DedSins/Almagest/server/internal/blobs"
	"github.com/7DedSins/Almagest/server/internal/format"
	"github.com/7DedSins/Almagest/server/internal/store"
)

// copyJSON is the schema Copy of the API reference.
type copyJSON struct {
	State  blobs.State `json:"state"`
	Copied int64       `json:"copied"`
	Reason *string     `json:"reason"`
}

func describeCopy(status blobs.Status) copyJSON {
	out := copyJSON{State: status.State, Copied: status.Copied}

	if status.Err != nil {
		// "urn:almagest:problem:no-space" gives the reason "no-space". An error of the server itself gives "failed".
		reason := strings.TrimPrefix(copyProblem(status.Err).Type, "urn:almagest:problem:")

		if reason == "internal" {
			reason = "failed"
		}

		out.Reason = &reason
	}

	return out
}

// copyProblem is the answer for an error of the cache.
func copyProblem(err error) problem {
	switch {
	case errors.Is(err, blobs.ErrStorageOff):
		return storageOff
	case errors.Is(err, blobs.ErrNoSpace):
		return noSpace
	case errors.Is(err, blobs.ErrChanged):
		return fileChanged
	case errors.Is(err, blobs.ErrMissing):
		return fileMissing
	default:
		return internalProblem
	}
}

// downloadFile finds the file of the address for the three calls below. When it gives false, the answer was written already.
func (s *Server) downloadFile(w http.ResponseWriter, r *http.Request) (store.DownloadFile, bool) {
	if _, ok := readQuery(w, r); !ok {
		return store.DownloadFile{}, false
	}

	file, err := s.options.Catalog.DownloadFile(r.Context(), r.PathValue("id"))

	if errors.Is(err, store.ErrNotFound) {
		writeProblem(w, notFound)
		return store.DownloadFile{}, false
	}

	if err != nil {
		s.fail(w, r, "book file lookup failed", err)
		return store.DownloadFile{}, false
	}

	return file, true
}

// getCopy is GET /api/v1/files/{id}/copy.
func (s *Server) getCopy(w http.ResponseWriter, r *http.Request) {
	file, ok := s.downloadFile(w, r)

	if !ok {
		return
	}

	writeJSON(w, http.StatusOK, "application/json", describeCopy(s.options.Copies.Status(file.File)))
}

// startCopy is POST /api/v1/files/{id}/copy.
func (s *Server) startCopy(w http.ResponseWriter, r *http.Request) {
	file, ok := s.downloadFile(w, r)

	if !ok {
		return
	}

	err := s.options.Copies.Start(file.File)
	status := s.options.Copies.Status(file.File)

	if err != nil {
		status = blobs.Status{State: blobs.Failed, Err: err}

		if copyProblem(err) == internalProblem {
			s.options.Logger.Error("book copy could not start", "file_id", file.ID, "error", err)
		}
	}

	writeJSON(w, http.StatusOK, "application/json", describeCopy(status))
}

// download is GET and HEAD /api/v1/files/{id}/download.
func (s *Server) download(w http.ResponseWriter, r *http.Request) {
	file, ok := s.downloadFile(w, r)

	if !ok {
		return
	}

	// Only a copy that was complete before this request gets an ETag, so that the first answer for a book is always the same.
	ready := s.options.Copies.Status(file.File).State == blobs.Ready

	// HEAD asks about the file only, so it starts no copy.
	if r.Method == http.MethodHead {
		downloadHeaders(w, file)
		w.Header().Set("Content-Length", strconv.FormatInt(file.Size, 10))
		w.Header().Set("Accept-Ranges", "bytes")

		if ready && file.SHA256 != "" {
			w.Header().Set("ETag", strconv.Quote(file.SHA256))
		}

		w.WriteHeader(http.StatusOK)
		return
	}

	reader, err := s.options.Copies.Open(r.Context(), file.File)

	if err != nil {
		s.downloadError(w, r, err)
		return
	}

	defer reader.Close()

	downloadHeaders(w, file)
	sha := reader.SHA256()

	// reader.SHA256() is "" while the copy still runs.
	if ready && sha != "" {
		w.Header().Set("ETag", strconv.Quote(sha))
	}

	http.ServeContent(w, r, "", time.Time{}, reader)
}

// downloadError answers when there is no byte to send.
func (s *Server) downloadError(w http.ResponseWriter, r *http.Request, err error) {
	if r.Context().Err() != nil {
		return
	}

	p := copyProblem(err)

	if p == internalProblem {
		s.fail(w, r, "book download failed", err)
		return
	}

	writeProblem(w, p)
}

func downloadHeaders(w http.ResponseWriter, file store.DownloadFile) {
	kind, _ := format.Get(file.Format)
	w.Header().Set("Content-Type", kind.MediaType)
	w.Header().Set("Content-Disposition", attachment(downloadName(file)))
	w.Header().Set("Cache-Control", "private, no-cache")
}

// downloadName gives "Title - Author.epub". Both names come from strangers, so they are cleaned for every system.
func downloadName(file store.DownloadFile) string {
	title, author := cleanDownloadPart(file.Title), cleanDownloadPart(file.Author)
	name := title

	switch {
	case title == "":
		name = author
	case author != "":
		name += " - " + author
	}

	if name == "" {
		name = "book"
	}

	ext := downloadEnding(file)
	limit := 150 - len(ext)
	name = cutDownloadName(name, limit)

	if reservedDownloadName(name) {
		name = "_" + cutDownloadName(name, limit-1)
	}

	return name + ext
}

// downloadEnding keeps the ending of the file when the format knows it, for example ".kepub.epub" or ".fbz".
func downloadEnding(file store.DownloadFile) string {
	kind, ok := format.Get(file.Format)

	if !ok {
		return ""
	}

	path := strings.ToLower(file.Path)
	var longest string

	for _, ending := range kind.Endings {
		if len(ending) > len(longest) && strings.HasSuffix(path, ending) {
			longest = ending
		}
	}

	if longest == "" {
		return kind.Endings[0]
	}

	return longest
}

// cleanDownloadPart turns "Dune: Part 1/2" into "Dune Part 1 2".
func cleanDownloadPart(part string) string {
	part = strings.ToValidUTF8(part, "")
	part = strings.Map(func(r rune) rune {
		switch {
		case unicode.IsSpace(r), strings.ContainsRune(`/\:*?"<>|`, r):
			return ' '
		case unicode.Is(unicode.Cc, r), unicode.Is(unicode.Cf, r):
			return -1
		default:
			return r
		}
	}, part)
	return strings.Trim(strings.Join(strings.Fields(part), " "), " .")
}

// cutDownloadName keeps at most limit bytes and no half letter.
func cutDownloadName(name string, limit int) string {
	if len(name) <= limit {
		return name
	}

	// A cut inside "é" goes back to the start of that letter.
	for !utf8.RuneStart(name[limit]) {
		limit--
	}

	return strings.TrimRight(name[:limit], " .")
}

// reservedDownloadName is true for names that Windows keeps for devices, such as "CON", "com1.txt" or "LPT²".
func reservedDownloadName(name string) bool {
	first, _, _ := strings.Cut(name, ".")
	first = strings.ToUpper(strings.TrimRight(first, " "))

	switch first {
	case "CON", "PRN", "AUX", "NUL":
		return true
	}

	if strings.HasPrefix(first, "COM") || strings.HasPrefix(first, "LPT") {
		last, n := utf8.DecodeRuneInString(first[3:])
		return len(first) == 3+n && strings.ContainsRune("0123456789¹²³", last)
	}

	return false
}

// attachment gives the header Content-Disposition, with the name once in plain ASCII and once in UTF-8 for programs that can read it.
func attachment(name string) string {
	ascii := strings.Map(func(r rune) rune {
		if r < ' ' || r > '~' || strings.ContainsRune(`"\%`, r) {
			return '_'
		}

		return r
	}, name)

	var encoded strings.Builder
	const hex = "0123456789ABCDEF"

	// "é" uses the two UTF-8 bytes C3 A9, so it becomes "%C3%A9".
	for i := 0; i < len(name); i++ {
		b := name[i]

		if b >= 'A' && b <= 'Z' || b >= 'a' && b <= 'z' || b >= '0' && b <= '9' || strings.ContainsRune("-._~", rune(b)) {
			encoded.WriteByte(b)
		} else {
			encoded.WriteByte('%')
			encoded.WriteByte(hex[b>>4])
			encoded.WriteByte(hex[b&15])
		}
	}

	return `attachment; filename="` + ascii + `"; filename*=UTF-8''` + encoded.String()
}
