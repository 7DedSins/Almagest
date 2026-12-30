package api

import (
	"net/http"
	"os"
	"strconv"

	"github.com/7DedSins/Almagest/server/internal/cover"
)

// cover is GET /api/v1/covers/{key}/{file}, for example .../320.jpg. The key comes from the picture itself, so the answer never changes and a browser may keep it for a year.
func (s *Server) cover(w http.ResponseWriter, r *http.Request) {
	key, name := r.PathValue("key"), r.PathValue("file")

	if !validCoverKey(key) {
		writeProblem(w, notFound)
		return
	}

	var width int

	for _, candidate := range cover.Widths {
		if name == strconv.Itoa(candidate)+".jpg" {
			width = candidate
			break
		}
	}

	if width == 0 {
		writeProblem(w, notFound)
		return
	}

	if _, ok := readQuery(w, r); !ok {
		return
	}

	file, err := os.Open(cover.CopyPath(s.options.DataDir, key, width))

	if err != nil {
		writeProblem(w, notFound)
		return
	}

	defer file.Close()
	info, err := file.Stat()

	// A folder with this name would open too.
	if err != nil || !info.Mode().IsRegular() {
		writeProblem(w, notFound)
		return
	}

	w.Header().Set("Content-Type", "image/jpeg")
	w.Header().Set("Cache-Control", "private, max-age=31536000, immutable")
	w.Header().Set("ETag", `"`+key+"-"+strconv.Itoa(width)+`"`)
	http.ServeContent(w, r, name, info.ModTime(), file)
}

// validCoverKey accepts 32 of the characters 0-9 and a-f. The key becomes a part of a path, so nothing like ".." may get through.
func validCoverKey(key string) bool {
	if len(key) != 32 {
		return false
	}

	for _, ch := range key {
		if (ch < '0' || ch > '9') && (ch < 'a' || ch > 'f') {
			return false
		}
	}

	return true
}
