package api

import (
	"database/sql"
	"fmt"
	"net/http"

	"github.com/7DedSins/Almagest/server/internal/store"
)

// healthz reports that the process is running. It does not touch the database.
func healthz(w http.ResponseWriter, r *http.Request) {
	fmt.Fprintln(w, "ok")
}

// readyz reports whether this process can take traffic.
// The returned function closes over db. The body stays "ok" or "not ready"; the error text does not.
func readyz(db *sql.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if err := store.Ready(db); err != nil {
			http.Error(w, "not ready", http.StatusServiceUnavailable)
			return
		}

		fmt.Fprintln(w, "ok")
	}
}
