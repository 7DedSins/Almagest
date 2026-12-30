package scan

import (
	"path"
	"strings"

	"github.com/7DedSins/Almagest/server/internal/format"
	"github.com/7DedSins/Almagest/server/internal/source"
	"github.com/7DedSins/Almagest/server/internal/store"
)

// sortOut divides the content of one folder into book files to save and subfolders to visit. The rest is counted or is a problem.
// It deletes every file that it sees from unseen. hasEntries is false for a folder without any content that matters.
func (r *Report) sortOut(current folder, entries []source.Entry, options Options, unseen map[string]store.File) (files []store.FoundFile, folders []folder, hasEntries bool) {
	for _, entry := range entries {
		if Ignored(entry) {
			continue
		}

		hasEntries = true

		// "Herbert" and "Dune.epub" give "Herbert/Dune.epub". "." and "Dune.epub" give "Dune.epub".
		name := path.Join(current.path, entry.Name)

		switch {
		case entry.Err != nil:
			r.Problems = append(r.Problems, Problem{Path: name, Err: entry.Err})
		case entry.Dir && current.depth == options.MaxDepth:
			r.Problems = append(r.Problems, Problem{Path: name, Err: ErrTooDeep})
		case entry.Dir:
			folders = append(folders, folder{path: name, depth: current.depth + 1})
		default:
			// This is before pick. A "story.txt" that was listed once is still on the disk when text files are switched off.
			delete(unseen, name)

			// formatName is "EPUB" for "Dune.epub" and "" for a file that is left out.
			if formatName := r.pick(entry.Name, options); formatName != "" {
				files = append(files, store.FoundFile{Path: name, Size: entry.Size, ModTime: entry.ModTime, Tag: entry.Tag, Format: formatName})
			}
		}
	}

	return files, folders, hasEntries
}

// Ignored is true for things that are never books and that nobody wants to read about in a report. The list of folders in the browser leaves them out too.
func Ignored(entry source.Entry) bool {
	// A Mac leaves "._Dune.epub" beside "Dune.epub" on a shared disk. It has a book ending and is not a book.
	if strings.HasPrefix(entry.Name, ".") {
		return true
	}

	// A bad link does not say whether it is a folder. An ordinary file with such a name goes on to pick.
	if !entry.Dir && entry.Err == nil {
		return false
	}

	// Synology, QNAP, Windows and Linux make these folders for thumbnails, deleted files and repairs.
	switch strings.ToLower(entry.Name) {
	case "@eadir", "#recycle", "#snapshot", "$recycle.bin", "system volume information", "lost+found":
		return true
	}

	return false
}

// pick gives the format of a file that belongs in this library. For all others it counts why not and gives "".
func (r *Report) pick(name string, options Options) string {
	found, known := format.ByName(name)

	switch {
	case !known:
		r.OtherSkipped++
	case found.Kind != options.Kind:
		// "notes.txt" beside an audiobook counts here, because no setting would list it there.
		r.KindSkipped++
	case !options.TextFiles && (found.Name == "TXT" || found.Name == "MARKDOWN" || found.Name == "HTML"):
		r.TextSkipped++
	default:
		return found.Name
	}

	return ""
}
