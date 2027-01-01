package scan

import (
	"context"
	"errors"
	"fmt"
	"io/fs"

	"github.com/7DedSins/Almagest/server/internal/bookfile"
	"github.com/7DedSins/Almagest/server/internal/cover"
	"github.com/7DedSins/Almagest/server/internal/format"
	"github.com/7DedSins/Almagest/server/internal/meta"
	"github.com/7DedSins/Almagest/server/internal/mountio"
	"github.com/7DedSins/Almagest/server/internal/source"
	"github.com/7DedSins/Almagest/server/internal/store"
)

// ReadReport says what opening the books of one source gave.
type ReadReport struct {
	Total        int       // Files that waited at the start.
	Opened       int       // Files that are done now, the bad ones included.
	Bad          []Problem // Books that cannot be read. The reason stays until the file changes or a newer reader tries it.
	Later        []Problem // Files that nobody could judge now. The next scan tries them again.
	Covers       int       // Books of this scan whose own cover was saved.
	FolderCovers int       // Images in folders that were read, the unusable ones not included.
	FolderLater  []Problem // Folder images that the next scan will try again.
}

// ErrSlowStorage says that three books in a row took too long. All others would take just as long now.
var ErrSlowStorage = errors.New("the storage is too slow now")

// ReaderVersions gives the number of the reader for each format, for example 4 for EPUB. When a reader learns something new, it gets a higher number, and
// the next scan opens all files of that format again. Audiobooks are not in the list yet: 300 MP3 files are one book and not 300.
func ReaderVersions() map[string]int {
	versions := make(map[string]int)

	for _, f := range format.All() {
		if f.Kind == format.Ebook {
			versions[f.Name] = 1
		}
	}

	versions["EPUB"] = 4
	versions["KEPUB"] = 4
	versions["PDF"] = 4
	return versions
}

// Read opens the new and changed books of a source, and those that a newer reader wants to see again, one by one, and makes a book in the catalog for
// each. Run must have saved the files before.
// Every book is saved at once. After a stop or an error, the next call goes on with the files that are left.
// Small copies of the covers go into the folder covers.
// progress may be nil. It is told how many of the files are done, first 0 and then after each file.
func Read(ctx context.Context, catalog *store.Catalog, src source.Source, covers *cover.Folder, progress func(done, total int)) (ReadReport, error) {
	const pageSize = 100
	versions := ReaderVersions()
	sourceID := src.ID()
	total, err := catalog.CountUnread(ctx, sourceID, versions)
	report := ReadReport{Total: total}

	if err != nil {
		return report, err
	}

	if total != 0 && progress != nil {
		progress(0, total)
	}

	var after string
	var slowInARow int

	for total != 0 {
		files, err := catalog.Unread(ctx, sourceID, versions, after, pageSize)

		if err != nil {
			return report, err
		}

		for _, file := range files {
			slow, err := report.readOne(ctx, catalog, src, covers, file, versions[file.Format])

			if err != nil {
				return report, err
			}

			if progress != nil {
				progress(report.Opened+len(report.Later), total)
			}

			if !slow {
				slowInARow = 0
				continue
			}

			slowInARow++

			if slowInARow == 3 {
				return report, fmt.Errorf("open %q: %w", file.Path, ErrSlowStorage)
			}
		}

		// 250 files come as 100, 100 and 50. The page with 50 is the last one.
		if len(files) < pageSize {
			break
		}

		// The next page begins after this path. So a file that could not be opened now does not come again in this scan.
		after = files[len(files)-1].Path
	}

	if err := ctx.Err(); err != nil {
		return report, err
	}

	if report.Opened > 0 {
		if err := catalog.TidyFolders(ctx, sourceID); err != nil {
			return report, err
		}
	}

	return report, report.readFolderCovers(ctx, catalog, src, covers)
}

// readOne opens one book and saves it. An error means that no other book can be opened now either. slow is true when the time for this book was over.
func (r *ReadReport) readOne(ctx context.Context, catalog *store.Catalog, src source.Source, covers *cover.Folder, file store.File, version int) (slow bool, err error) {
	problem, quickHash, info, err := checkFile(ctx, src, file)
	var bookErr *bookfile.BookError

	switch {
	// The order matters: only the first case is the fault of the book.
	case errors.As(err, &bookErr):
		problem = bookErr
	case ctx.Err() != nil:
		return false, ctx.Err()
	case errors.Is(err, mountio.ErrUnreachable), errors.Is(err, source.ErrNotMounted):
		return false, fmt.Errorf("open %q: %w", file.Path, err)
	case errors.Is(err, fs.ErrNotExist):
		// One file that is gone was deleted just now. When the library folder is gone too, a disk was switched off, and all others would be "not there".
		if err := probeSource(ctx, src); err != nil {
			return false, err
		}

		r.Later = append(r.Later, Problem{Path: file.Path, Err: err})

		return false, nil
	case err != nil:
		r.Later = append(r.Later, Problem{Path: file.Path, Err: err})

		return errors.Is(err, bookfile.ErrTooSlow), nil
	}

	book := store.Book{
		Title: info.Title, SortTitle: info.SortTitle, Subtitle: info.Subtitle,
		Description: info.Description, Language: info.Language, Publisher: info.Publisher,
		Published: info.Published, Identifiers: info.Identifiers, Subjects: info.Subjects,
	}

	// The cover of a bad book is only used when the reader learned something about the book. Otherwise the old one stays.
	if len(info.Cover) != 0 && (problem == nil || info.Title != "") {
		saved, err := covers.Save(ctx, info.Cover, bookfile.DefaultLimits())

		if ctx.Err() != nil {
			return false, ctx.Err()
		}

		if err != nil && !errors.Is(err, cover.ErrPicture) {
			return false, fmt.Errorf("save the cover of %q: %w", file.Path, err)
		}

		book.Cover = store.Cover(saved)
	}

	// meta.Person and store.Person have the same fields, so Go can turn one into the other. The packages do not know each other.
	for _, person := range info.People {
		book.People = append(book.People, store.Person(person))
	}

	for _, series := range info.Series {
		book.Series = append(book.Series, store.Series(series))
	}

	content := store.FileContent{Version: version, QuickHash: quickHash, Book: book, PageCount: info.Pages}

	if problem != nil {
		content.Problem = problem.Error()
		content.BookRead = info.Title != ""
	}

	if err := catalog.SaveContent(ctx, file.ID, file.Tag, content); err != nil {
		if ctx.Err() != nil {
			return false, ctx.Err()
		}

		if errors.Is(err, store.ErrChanged) || errors.Is(err, store.ErrNotFound) {
			r.Later = append(r.Later, Problem{Path: file.Path, Err: err})

			return false, nil
		}

		return false, err
	}

	r.Opened++

	if book.Cover.Key != "" {
		r.Covers++
	}

	if problem != nil {
		r.Bad = append(r.Bad, Problem{Path: file.Path, Err: problem})
	}

	return false, nil
}

// checkFile looks at the first bytes of a file and calculates its fingerprint before reading any metadata.
// problem is the fault of the book, for example a web page that was saved as "Dune.epub". err is everything that went wrong on the way.
func checkFile(ctx context.Context, src source.Source, file store.File) (problem error, quickHash string, info meta.Info, err error) {
	opened, err := bookfile.Open(ctx, src, file.Path, file.Tag, bookfile.DefaultLimits())

	if err != nil {
		return nil, "", meta.Info{}, err
	}

	defer opened.Close()

	if opened.Size() == 0 {
		return errors.New("the file is empty"), "", meta.Info{}, nil
	}

	head := make([]byte, min(format.HeadSize, opened.Size()))

	if _, err := opened.ReadAt(head, 0); err != nil {
		return nil, "", meta.Info{}, err
	}

	// The first block is already in memory. Only the block at the end may need another read.
	quickHash, err = opened.QuickHash()

	if err != nil {
		return nil, "", meta.Info{}, err
	}

	// Unread gives only formats in ReaderVersions, which comes from the same list as Get.
	f, _ := format.Get(file.Format)

	if f.Check(head) == format.Differs {
		return fmt.Errorf("the content is not %s", f.Name), quickHash, meta.Info{}, nil
	}

	switch f.Name {
	case "EPUB", "KEPUB":
		info, err = meta.EPUB(opened)
	case "PDF":
		info, err = meta.PDF(opened)
	}

	return nil, quickHash, info, err
}
