package tests

import (
	"encoding/json"
	"testing"
	"unicode/utf8"

	"github.com/7DedSins/Almagest/server/internal/store"
)

// TestPathExamples shows the saved text for some names. In Go, "caf\xe9" is the byte E9,
// and `caf\xE9` between backquotes is the seven characters c, a, f, \, x, E and 9.
func TestPathExamples(t *testing.T) {
	for _, tc := range []struct {
		name  string
		saved string
	}{
		{"book.epub", "book.epub"},
		{"100%: part one\n.epub", "100%: part one\n.epub"},
		{"caf\xe9.epub", `caf\xE9.epub`},
		{`back\slash.epub`, `back\\slash.epub`},
		{`literal\xE9.epub`, `literal\\xE9.epub`},
		{"real\uFFFD.epub", "real\uFFFD.epub"},
		{"folder/book.epub", "folder/book.epub"},
		{"", ""},
	} {
		if got := store.EncodePath(tc.name); got != tc.saved {
			t.Errorf("EncodePath(%q) = %q, want %q", tc.name, got, tc.saved)
		}

		if got, err := store.DecodePath(tc.saved); err != nil || got != tc.name {
			t.Errorf("DecodePath(%q) = %q, error = %v, want %q", tc.saved, got, err, tc.name)
		}
	}
}

// TestPathEveryByteAndPair checks that every name comes back exactly and that no two names share a saved text.
func TestPathEveryByteAndPair(t *testing.T) {
	seen := make(map[string]string, 65536)
	check := func(name string) {
		t.Helper()
		saved := store.EncodePath(name)

		if !utf8.ValidString(saved) {
			t.Fatalf("EncodePath(%q) = invalid UTF-8 %q", name, saved)
		}

		if other, ok := seen[saved]; ok {
			t.Fatalf("%q and %q both encode to %q", name, other, saved)
		}

		seen[saved] = name

		if got, err := store.DecodePath(saved); err != nil || got != name {
			t.Fatalf("DecodePath(%q) = %q, error = %v, want %q", saved, got, err, name)
		}
	}

	for i := range 256 {
		check(string([]byte{'a', byte(i), 'b'}))
	}

	if len(seen) != 256 {
		t.Fatalf("single byte encodings = %d, want 256", len(seen))
	}

	clear(seen)

	for i := range 256 {
		for j := range 256 {
			check(string([]byte{byte(i), byte(j)}))
		}
	}

	if len(seen) != 65536 {
		t.Fatalf("pair encodings = %d, want 65536", len(seen))
	}
}

// TestPathRefusesNoncanonicalText checks text that EncodePath never writes. `\x41` is "A", which needs no escape.
func TestPathRefusesNoncanonicalText(t *testing.T) {
	for _, saved := range []string{
		`\`, `a\`, `\q`, `\x`, `\x4`, `\xGG`, `\xe9`, `\x41`, `\x5C`, `\x00`,
		`\xC3\xA9`, `\xEF\xBF\xBD`, "caf\xe9.epub",
	} {
		if got, err := store.DecodePath(saved); err == nil || got != "" {
			t.Errorf("DecodePath(%q) = %q, error = %v, want empty string and an error", saved, got, err)
		}
	}
}

// TestPathJSONKeepsNamesDifferent checks that an app can tell two names apart. JSON writes one backslash as two.
// Without EncodePath, both names would become the same text in JSON.
func TestPathJSONKeepsNamesDifferent(t *testing.T) {
	for _, tc := range []struct {
		name string
		json string
	}{
		{"caf\xe9", `"caf\\xE9"`},
		{"caf\xe8", `"caf\\xE8"`},
	} {
		got, err := json.Marshal(store.EncodePath(tc.name))

		if err != nil || string(got) != tc.json {
			t.Fatalf("JSON for %q = %s, error = %v, want %s", tc.name, got, err, tc.json)
		}
	}
}

// TestPathSQLiteLookup checks that a search for one odd name finds that file and not the similar one.
func TestPathSQLiteLookup(t *testing.T) {
	db := catalogDB(t)
	name := "caf\xe9.epub"
	catalogExec(t, db, catalogInsertFile, "e9", "s", store.EncodePath(name), "EPUB", nil, nil)
	catalogExec(t, db, catalogInsertFile, "e8", "s", store.EncodePath("caf\xe8.epub"), "EPUB", nil, nil)
	snapshotValue(t, db.QueryRow("SELECT COUNT(*) FROM files WHERE source_id = 's' AND path = ?", store.EncodePath(name)), 1)
	snapshotValue(t, db.QueryRow("SELECT id FROM files WHERE source_id = 's' AND path = ?", store.EncodePath(name)), "e9")
}
