// Package cover makes and stores small copies of pictures.
package cover

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"image"
	"image/jpeg"
	"os"
	"path/filepath"
	"strconv"

	"github.com/7DedSins/Almagest/server/internal/bookfile"
)

// Cover says where the saved copies of a picture are and how it looks. The zero value means: no cover.
type Cover struct {
	Key       string  // Names the files, 32 hex digits.
	Palette   string  // "#1b3a5c #46566a #ffffff": strongest, quiet and text colours.
	ThumbHash string  // Base64.
	Ratio     float64 // Width divided by height, about 0.6667 for most books.
}

// Widths lists the bounding widths of the saved copies, smallest first.
var Widths = []int{160, 320, 640}

// ErrPicture means the input cannot be made into a cover.
var ErrPicture = errors.New("the picture cannot be used")

// Folder holds the path of the directory with all saved covers.
type Folder struct {
	dataDir string
}

// Exists tells whether the cover directory is already there.
func Exists(dataDir string) (bool, error) {
	name := filepath.Join(dataDir, "derived", "covers")
	err := checkDirectory(name)

	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}

	return err == nil, err
}

// Open makes the two directories below dataDir. A missing dataDir is an error.
func Open(dataDir string) (*Folder, error) {
	derived := filepath.Join(dataDir, "derived")
	dir := filepath.Join(derived, "covers")

	for _, name := range []string{derived, dir} {
		if err := makeDirectory(name); err != nil {
			return nil, err
		}
	}

	return &Folder{dataDir: dataDir}, nil
}

// makeDirectory creates one private directory or checks the directory that was already there.
func makeDirectory(name string) error {
	err := os.Mkdir(name, 0700)

	if errors.Is(err, os.ErrExist) {
		return checkDirectory(name)
	}

	return err
}

// checkDirectory reports an error if the path cannot hold files.
func checkDirectory(name string) error {
	info, err := os.Stat(name)

	if err != nil {
		return err
	}

	if !info.IsDir() {
		return &os.PathError{Op: "use directory", Path: name, Err: os.ErrInvalid}
	}

	return nil
}

// Path gives the file for a key and a bounding width.
func (f *Folder) Path(key string, width int) string {
	return CopyPath(f.dataDir, key, width)
}

// CopyPath gives the JPEG path for a valid cover key and width, without opening a folder.
func CopyPath(dataDir, key string, width int) string {
	return filepath.Join(dataDir, "derived", "covers", key[:2], key+"-"+strconv.Itoa(width)+".jpg")
}

// Save makes the copies and the display information from the given picture file.
func (f *Folder) Save(ctx context.Context, data []byte, limits bookfile.Limits) (Cover, error) {
	img, err := readPicture(ctx, data, limits)

	if err != nil {
		return Cover{}, err
	}

	// Increase 1 when the copies change, so a browser that kept an old copy asks for the new one.
	hash := sha256.New()
	hash.Write([]byte("almagest cover 1\n"))
	hash.Write(data)
	key := hex.EncodeToString(hash.Sum(nil)[:16])
	size := img.Bounds().Size()
	copies := make([]*image.RGBA, len(Widths))

	for i := len(Widths) - 1; i >= 0; i-- {
		if err := ctx.Err(); err != nil {
			return Cover{}, err
		}

		target := fit(size, Widths[i], 2*Widths[i])
		copies[i] = shrink(img, target.X, target.Y)
		img = copies[i]
	}

	result := Cover{
		Key:       key,
		Palette:   palette(copies[0]),
		ThumbHash: thumbHash(copies[0]),
		Ratio:     float64(size.X) / float64(size.Y),
	}

	if err := ctx.Err(); err != nil {
		return Cover{}, err
	}

	if err := makeDirectory(filepath.Dir(f.Path(key, Widths[0]))); err != nil {
		return Cover{}, err
	}

	for i, width := range Widths {
		if err := ctx.Err(); err != nil {
			return Cover{}, err
		}

		if err := writeCopy(f.Path(key, width), copies[i]); err != nil {
			return Cover{}, err
		}
	}

	return result, nil
}

// writeCopy keeps an existing nonempty copy or puts a complete new copy in its place.
func writeCopy(name string, img image.Image) error {
	info, err := os.Stat(name)

	if err == nil && info.Mode().IsRegular() && info.Size() > 0 {
		return nil
	}

	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}

	file, err := os.CreateTemp(filepath.Dir(name), ".cover-*.jpg")

	if err != nil {
		return err
	}

	// After an error, half a file must not stay behind. When all went well, the file has another name by then, and Remove finds nothing.
	defer os.Remove(file.Name())
	err = jpeg.Encode(file, img, &jpeg.Options{Quality: 85})

	if err == nil {
		// Sync keeps a power cut from leaving an empty copy under a good name.
		err = file.Sync()
	}

	closeErr := file.Close()

	if err != nil {
		return err
	}

	if closeErr != nil {
		return closeErr
	}

	return os.Rename(file.Name(), name)
}
