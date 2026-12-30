package api

import (
	_ "embed" // For the go:embed line below.
	"net/http"
)

// reference is the file openapi.yaml, packed into the program at compile time. It describes every address in the table. A test compares the two.
//
//go:embed openapi.yaml
var reference []byte

// openapi is GET /api/v1/openapi.yaml. An app can find out what this version of the server can do.
func (s *Server) openapi(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/yaml")
	w.Header().Set("Cache-Control", "no-cache")
	w.Write(reference)
}
