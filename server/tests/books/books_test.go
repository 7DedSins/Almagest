//go:build books

// Package books reads real public-domain books and compares what Almagest finds in them. It downloads about 20 files from Project Gutenberg, so
// nobody starts it by accident and GitHub never runs it:
//
//	cd server
//	go test -tags books ./tests/books -count=1 -v -dir /tmp/gutenberg
//
// The folder must exist. Files that are in it already are not downloaded again. Books never belong in the repository.
package books

import (
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/7DedSins/Almagest/server/internal/bookfile"
	"github.com/7DedSins/Almagest/server/internal/meta"
	"github.com/7DedSins/Almagest/server/internal/source"
)

var dir = flag.String("dir", "", "an existing folder for the downloaded books")

// books are numbers of Project Gutenberg with what its own pages say about them.
var books = []struct {
	number                  int
	title, author, language string
}{
	{11, "Alice's Adventures in Wonderland", "Lewis Carroll", "en"},
	{35, "The Time Machine", "H. G. Wells", "en"},
	{43, "The strange case of Dr. Jekyll and Mr. Hyde", "Robert Louis Stevenson", "en"},
	{76, "Adventures of Huckleberry Finn", "Mark Twain", "en"},
	{84, "Frankenstein; or, the modern prometheus", "Mary Wollstonecraft Shelley", "en"},
	{98, "A Tale of Two Cities", "Charles Dickens", "en"},
	{120, "Treasure Island", "Robert Louis Stevenson", "en"},
	{158, "Emma", "Jane Austen", "en"},
	{174, "The Picture of Dorian Gray", "Oscar Wilde", "en"},
	{345, "Dracula", "Bram Stoker", "en"},
	{1012, "La Divina Commedia di Dante", "Dante Alighieri", "it"},
	{1342, "Pride and Prejudice", "Jane Austen", "en"},
	{1400, "Great Expectations", "Charles Dickens", "en"},
	{1661, "The Adventures of Sherlock Holmes", "Arthur Conan Doyle", "en"},
	{2000, "Don Quijote", "Miguel de Cervantes Saavedra", "es"},
	{2600, "War and Peace", "graf Leo Tolstoy", "en"},
	{2701, "Moby Dick; Or, The Whale", "Herman Melville", "en"},
	{4650, "Candide, ou l'optimisme", "Voltaire", "fr"},
	{5200, "Metamorphosis", "Franz Kafka", "en"},
	{22367, "Die Verwandlung", "Franz Kafka", "de"},
}

func TestRealBooks(t *testing.T) {
	if *dir == "" {
		t.Fatal("give an existing folder: -dir /tmp/gutenberg")
	}

	src, err := source.NewFS("books", *dir, source.ProfileLocal)

	if err != nil {
		t.Fatal(err)
	}

	for i, book := range books {
		// Every second book is taken in the other kind of EPUB that Project Gutenberg makes: version 3 with pictures, and version 2 without.
		// The pictures of number 120 are too large for download.
		name := fmt.Sprintf("pg%d.epub", book.number)

		if i%2 == 0 && book.number != 120 {
			name = fmt.Sprintf("pg%d-images-3.epub", book.number)
		}

		download(t, fmt.Sprintf("https://www.gutenberg.org/cache/epub/%d/%s", book.number, name), filepath.Join(*dir, name))
		info, usage := read(t, src, name)
		author := ""

		if len(info.People) > 0 {
			author = info.People[0].Name
		}

		t.Logf("%-26s %d questions %4d KB  %+v", name, usage.Questions, usage.Bytes>>10, info)

		// The pages use other quotation marks and capitals than the files.
		if !same(info.Title, book.title) || !same(author, book.author) || !same(info.Language, book.language) {
			t.Errorf("%s: got %q by %q in %q, want %q by %q in %q", name, info.Title, author, info.Language, book.title, book.author, book.language)
		}
	}
}

func same(a, b string) bool {
	return strings.EqualFold(strings.ReplaceAll(a, "’", "'"), strings.ReplaceAll(b, "’", "'"))
}

// download fetches a file, unless it is there already.
func download(t *testing.T, address, file string) {
	t.Helper()

	if _, err := os.Stat(file); err == nil {
		return
	}

	// One file every 2 seconds is polite to a free service.
	time.Sleep(2 * time.Second)
	client := http.Client{Timeout: time.Minute}
	response, err := client.Get(address)

	if err != nil {
		t.Fatal(err)
	}

	defer response.Body.Close()

	if response.StatusCode != http.StatusOK {
		t.Fatalf("%s: %s", address, response.Status)
	}

	const limit = 20 << 20
	// One byte more than allowed shows that the file is too large. Half a book would look like a damaged one.
	data, err := io.ReadAll(io.LimitReader(response.Body, limit+1))

	if err != nil || len(data) > limit {
		t.Fatalf("%s: %d bytes, error %v", address, len(data), err)
	}

	if err := os.WriteFile(file, data, 0o600); err != nil {
		t.Fatal(err)
	}
}

// read opens a book as a scan does it.
func read(t *testing.T, src source.Source, name string) (meta.Info, bookfile.Usage) {
	t.Helper()
	entries, err := source.ListAll(t.Context(), src, ".")

	if err != nil {
		t.Fatal(err)
	}

	for _, entry := range entries {
		if entry.Name != name {
			continue
		}

		file, err := bookfile.Open(t.Context(), src, name, entry.Tag, bookfile.DefaultLimits())

		if err != nil {
			t.Fatal(err)
		}

		defer file.Close()

		if _, err := file.QuickHash(); err != nil {
			t.Fatal(err)
		}

		info, err := meta.EPUB(file)

		if err != nil {
			t.Errorf("%s: %v", name, err)
		}

		return info, file.Usage()
	}

	t.Fatalf("%s is not in the folder", name)
	return meta.Info{}, bookfile.Usage{}
}
