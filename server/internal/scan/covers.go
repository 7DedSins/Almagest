package scan

import (
	"context"
	"errors"
	"fmt"
	"path"
	"slices"
	"strings"

	"github.com/7DedSins/Almagest/server/internal/bookfile"
	"github.com/7DedSins/Almagest/server/internal/cover"
	"github.com/7DedSins/Almagest/server/internal/mountio"
	"github.com/7DedSins/Almagest/server/internal/source"
	"github.com/7DedSins/Almagest/server/internal/store"
)

// folderCoverVersion increases when the reader learns to make new covers from folder images.
const folderCoverVersion = 1

// pickFolderCover gives the preferred usable image entry, breaking ties by the original name.
func pickFolderCover(folder string, entries []source.Entry) store.FolderCover {
	best := store.FolderCover{Folder: folder}
	names := [...]string{"cover.jpg", "cover.jpeg", "cover.png", "cover.webp", "cover.gif"}
	rank := len(names)

	for _, entry := range entries {
		if entry.Dir || entry.Err != nil || ignored(entry) {
			continue
		}

		i := slices.Index(names[:], strings.ToLower(entry.Name))

		if i >= 0 && (i < rank || (i == rank && entry.Name < best.Name)) {
			best.Name, best.Tag = entry.Name, entry.Tag
			rank = i
		}
	}

	return best
}

// readFolderCovers records usable and unusable pictures, then updates the books that can use them.
func (r *ReadReport) readFolderCovers(ctx context.Context, catalog *store.Catalog, src source.Source, covers *cover.Folder) error {
	found, err := catalog.UnreadFolderCovers(ctx, src.ID(), folderCoverVersion)

	if err != nil {
		return err
	}

	limits := bookfile.DefaultLimits()
	var slowInARow int

	for _, picture := range found {
		name := path.Join(picture.Folder, picture.Name)
		data, err := readFolderPicture(ctx, src, name, picture.Tag, limits)
		var saved cover.Cover
		var bad *bookfile.BookError

		switch {
		case ctx.Err() != nil:
			return ctx.Err()
		case errors.Is(err, mountio.ErrUnreachable), errors.Is(err, source.ErrNotMounted):
			return fmt.Errorf("open %q: %w", name, err)
		case errors.As(err, &bad), errors.Is(err, cover.ErrPicture):
			// An unusable picture is marked as read without a cover.
		case err != nil:
			r.FolderLater = append(r.FolderLater, Problem{Path: name, Err: err})

			if !errors.Is(err, bookfile.ErrTooSlow) {
				slowInARow = 0
				continue
			}

			slowInARow++

			// As for books: when three in a row took too long, the others would too.
			if slowInARow == 3 {
				return fmt.Errorf("open %q: %w", name, ErrSlowStorage)
			}

			continue
		default:
			saved, err = covers.Save(ctx, data, limits)

			if ctx.Err() != nil {
				return ctx.Err()
			}

			if err != nil && !errors.Is(err, cover.ErrPicture) {
				return fmt.Errorf("save the cover of %q: %w", name, err)
			}
		}

		slowInARow = 0
		err = catalog.SaveFolderCover(ctx, src.ID(), picture, folderCoverVersion, store.Cover(saved))

		if ctx.Err() != nil {
			return ctx.Err()
		}

		if errors.Is(err, store.ErrChanged) {
			r.FolderLater = append(r.FolderLater, Problem{Path: name, Err: err})
			continue
		}

		if err != nil {
			return err
		}

		if saved.Key != "" {
			r.FolderCovers++
		}
	}

	return catalog.ApplyFolderCovers(ctx, src.ID())
}

// readFolderPicture reads a whole picture within the file limit and closes it before decoding.
func readFolderPicture(ctx context.Context, src source.Source, name, tag string, limits bookfile.Limits) (data []byte, err error) {
	file, err := bookfile.Open(ctx, src, name, tag, limits)

	if err != nil {
		return nil, err
	}

	defer func() {
		if closeErr := file.Close(); closeErr != nil && err == nil {
			data, err = nil, closeErr
		}
	}()

	size := file.Size()

	if size < 1 {
		return nil, cover.ErrPicture
	}

	if size > limits.Picture {
		return nil, &bookfile.BookError{Kind: bookfile.ErrLimit, Detail: "the picture file is too large"}
	}

	data = make([]byte, size)

	if _, err := file.ReadAt(data, 0); err != nil {
		return nil, err
	}

	return data, nil
}
