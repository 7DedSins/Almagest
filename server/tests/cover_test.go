package tests

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"hash/crc32"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/7DedSins/Almagest/server/internal/bookfile"
	"github.com/7DedSins/Almagest/server/internal/cover"
)

// painted makes a picture where each pixel comes from this function.
func painted(width, height int, pixel func(x, y int) color.Color) image.Image {
	img := image.NewNRGBA(image.Rect(0, 0, width, height))

	for y := range height {
		for x := range width {
			img.Set(x, y, pixel(x, y))
		}
	}

	return img
}

func oneColor(width, height int, c color.Color) image.Image {
	return painted(width, height, func(int, int) color.Color { return c })
}

// sunset goes from dark blue at the top left to orange at the bottom right.
func sunset(width, height int) image.Image {
	return painted(width, height, func(x, y int) color.Color {
		across, down := float64(x)/float64(width), float64(y)/float64(height)
		return color.NRGBA{uint8(40 + 200*down), uint8(60 + 60*across), uint8(160 - 120*down), 255}
	})
}

func asPNG(t *testing.T, img image.Image) []byte {
	t.Helper()
	var out bytes.Buffer
	storeOK(t, png.Encode(&out, img))
	return out.Bytes()
}

func asJPEG(t *testing.T, img image.Image) []byte {
	t.Helper()
	var out bytes.Buffer
	storeOK(t, jpeg.Encode(&out, img, &jpeg.Options{Quality: 95}))
	return out.Bytes()
}

func asGIF(t *testing.T, img image.Image) []byte {
	t.Helper()
	var out bytes.Buffer
	storeOK(t, gif.Encode(&out, img, nil))
	return out.Bytes()
}

// These two WebP pictures have one pixel each. Web pages use them to find out what a browser can show.
const (
	webpLossless = "UklGRhoAAABXRUJQVlA4TA0AAAAvAAAAEAcQERGIiP4HAA=="
	webpLossy    = "UklGRiIAAABXRUJQVlA4IBYAAAAwAQCdASoBAAEADsD+JaQAA3AAAAAA"
)

func fromBase64(t *testing.T, text string) []byte {
	t.Helper()
	data, err := base64.StdEncoding.DecodeString(text)
	storeOK(t, err)
	return data
}

func coverFolder(t *testing.T) *cover.Folder {
	t.Helper()
	folder, err := cover.Open(testDir(t))
	storeOK(t, err)
	return folder
}

func saveCover(t *testing.T, folder *cover.Folder, data []byte) cover.Cover {
	t.Helper()
	saved, err := folder.Save(t.Context(), data, bookfile.DefaultLimits())
	storeOK(t, err)
	return saved
}

func readCopy(t *testing.T, folder *cover.Folder, key string, width int) image.Image {
	t.Helper()
	data, err := os.ReadFile(folder.Path(key, width))
	storeOK(t, err)
	img, err := jpeg.Decode(bytes.NewReader(data))
	storeOK(t, err)
	return img
}

// coverFiles gives the names of all files below the folder of the covers.
func coverFiles(t *testing.T, folder *cover.Folder) []string {
	t.Helper()
	var names []string
	root := filepath.Dir(filepath.Dir(folder.Path(strings.Repeat("a", 32), 160)))
	storeOK(t, filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
		if err == nil && !entry.IsDir() {
			names = append(names, entry.Name())
		}

		return err
	}))

	return names
}

func TestCoverSizes(t *testing.T) {
	storeWant(t, cover.Widths, []int{160, 320, 640})
	folder := coverFolder(t)

	for _, row := range []struct {
		width, height int
		want          [3]image.Point
	}{
		{1600, 2560, [3]image.Point{{160, 256}, {320, 512}, {640, 1024}}},
		{200, 300, [3]image.Point{{160, 240}, {200, 300}, {200, 300}}},
		{160, 240, [3]image.Point{{160, 240}, {160, 240}, {160, 240}}},
		{1, 1, [3]image.Point{{1, 1}, {1, 1}, {1, 1}}},
		{1000, 1, [3]image.Point{{160, 1}, {320, 1}, {640, 1}}},
		// The height is the limit here: 320, 640 and 1280.
		{10, 5000, [3]image.Point{{1, 320}, {1, 640}, {3, 1280}}},
		{1, 1000, [3]image.Point{{1, 320}, {1, 640}, {1, 1000}}},
		{1000, 2000, [3]image.Point{{160, 320}, {320, 640}, {640, 1280}}},
		{641, 641, [3]image.Point{{160, 160}, {320, 320}, {640, 640}}},
	} {
		saved := saveCover(t, folder, asPNG(t, sunset(row.width, row.height)))

		if math.Abs(saved.Ratio-float64(row.width)/float64(row.height)) > 0.0001 {
			t.Errorf("%dx%d has the ratio %f", row.width, row.height, saved.Ratio)
		}

		for i, width := range cover.Widths {
			if got := readCopy(t, folder, saved.Key, width).Bounds().Size(); got != row.want[i] {
				t.Errorf("%dx%d, copy %d is %v, want %v", row.width, row.height, width, got, row.want[i])
			}
		}
	}
}

func TestCoverFormats(t *testing.T) {
	folder := coverFolder(t)
	picture := sunset(300, 450)

	for name, data := range map[string][]byte{"png": asPNG(t, picture), "jpeg": asJPEG(t, picture), "gif": asGIF(t, picture)} {
		saved := saveCover(t, folder, data)
		got := readCopy(t, folder, saved.Key, 160)

		for _, at := range []image.Point{{5, 5}, {150, 5}, {80, 120}, {5, 230}, {150, 230}} {
			// A picture with 256 colours is further away from the true ones.
			wantNear(t, name, got.At(at.X, at.Y), picture.At(at.X*300/160, at.Y*450/240), map[bool]float64{true: 30, false: 6}[name == "gif"])
		}
	}

	for _, data := range []string{webpLossless, webpLossy} {
		if saved := saveCover(t, folder, fromBase64(t, data)); saved.Key == "" || saved.Ratio != 1 {
			t.Errorf("a WebP picture gave %+v", saved)
		}
	}

	grey := image.NewGray16(image.Rect(0, 0, 400, 600))
	saved := saveCover(t, folder, asPNG(t, grey))
	storeWant(t, saved.Palette, "#000000 #000000 #ffffff")
}

func wantNear(t *testing.T, name string, got, want color.Color, distance float64) {
	t.Helper()
	r1, g1, b1, _ := got.RGBA()
	r2, g2, b2, _ := want.RGBA()

	for _, pair := range [][2]uint32{{r1, r2}, {g1, g2}, {b1, b2}} {
		if math.Abs(float64(pair[0])-float64(pair[1]))/257 > distance {
			t.Errorf("%s: colour %d %d %d, want about %d %d %d", name, r1>>8, g1>>8, b1>>8, r2>>8, g2>>8, b2>>8)
			return
		}
	}
}

// TestCoverAverage: fine lines that are smaller than a new pixel become grey. A simpler way would skip pixels and show stripes.
func TestCoverAverage(t *testing.T) {
	folder := coverFolder(t)

	for name, picture := range map[string]image.Image{
		"every second pixel": painted(1280, 1280, func(x, y int) color.Color { return color.Gray{uint8((x + y) % 2 * 255)} }),
		"every second row":   painted(700, 1050, func(x, y int) color.Color { return color.Gray{uint8(y % 2 * 255)} }),
	} {
		saved := saveCover(t, folder, asPNG(t, picture))
		small := readCopy(t, folder, saved.Key, 160)

		for y := range small.Bounds().Dy() {
			for x := range small.Bounds().Dx() {
				if r, _, _, _ := small.At(x, y).RGBA(); r>>8 < 112 || r>>8 > 144 {
					t.Fatalf("%s: pixel %d,%d is %d, want about 128", name, x, y, r>>8)
				}
			}
		}
	}

	// 300 to 160 is 1.875 old pixels for each new one. The border at 150 must be at 80, and everything beside it must be pure.
	saved := saveCover(t, folder, asPNG(t, painted(300, 300, func(x, y int) color.Color {
		if x < 150 {
			return color.Black
		}

		return color.White
	})))
	small := readCopy(t, folder, saved.Key, 160)
	wantNear(t, "left of the border", small.At(70, 80), color.Black, 4)
	wantNear(t, "right of the border", small.At(90, 80), color.White, 4)
}

func TestCoverColors(t *testing.T) {
	folder := coverFolder(t)
	white, red := color.NRGBA{255, 255, 255, 255}, color.NRGBA{200, 16, 16, 255}
	// redRows is a white picture of 100x100 with this many red rows. Red weighs 1 + 8*184/255 = 6.77 times as much as white.
	redRows := func(rows int) image.Image {
		return painted(100, 100, func(x, y int) color.Color {
			if y < rows {
				return red
			}

			return white
		})
	}

	for name, row := range map[string]struct {
		picture image.Image
		want    string
	}{
		// Grey is 104.3, and 60 percent of the way from 17 to it is 69.4, which is 45 in hex.
		"one colour":          {oneColor(777, 1013, color.NRGBA{17, 130, 201, 255}), "#1182c9 #45738f #000000"},
		"dark":                {oneColor(300, 400, color.NRGBA{27, 58, 92, 255}), "#1b3a5c #2a3744 #ffffff"},
		"a little red":        {redRows(12), "#ffffff #ffffff #000000"},
		"more red":            {redRows(14), "#c81010 #7b3131 #ffffff"},
		"nothing but glass":   {oneColor(50, 50, color.NRGBA{9, 9, 9, 0}), "#ffffff #ffffff #000000"},
		"half glass":          {oneColor(50, 50, color.NRGBA{255, 0, 0, 51}), "#ffcccc #ead5d5 #000000"},
		"average in its box":  {painted(100, 100, func(x, y int) color.Color { return color.NRGBA{uint8(32 + x%2*8), 64, 64, 255} }), "#244040 #303b3b #ffffff"},
		"two boxes, same sum": {painted(100, 100, func(x, y int) color.Color { return color.Gray{uint8(200 - x%2*100)} }), "#646464 #646464 #ffffff"},
	} {
		if got := saveCover(t, folder, asPNG(t, row.picture)).Palette; got != row.want {
			t.Errorf("%s: %s, want %s", name, got, row.want)
		}
	}
}

// thumbPixel shows a ThumbHash as the published reader does it, for a picture without glass. across and down go from 0 to 1. The real reader makes the
// colours 1.25 times as strong, because that looks better. Here they stay as they are, to compare them.
func thumbPixel(hash []byte, across, down float64) (r, g, b float64) {
	head24 := int(hash[0]) | int(hash[1])<<8 | int(hash[2])<<16
	head16 := int(hash[3]) | int(hash[4])<<8
	lx, ly := head16&7, 7

	if head16>>15 != 0 {
		lx, ly = 7, head16&7
	}

	index := 0
	channel := func(dc, scale float64, nx, ny int) float64 {
		value := dc

		for cy := range ny {
			for cx := 0; cx*ny < nx*(ny-cy); cx++ {
				if cx == 0 && cy == 0 {
					continue
				}

				four := int(hash[5+index/2]) >> (index % 2 * 4) & 15
				index++
				value += (float64(four)/7.5 - 1) * scale * 2 * math.Cos(math.Pi*float64(cx)*across) * math.Cos(math.Pi*float64(cy)*down)
			}
		}

		return value
	}
	l := channel(float64(head24&63)/63, float64(head24>>18&31)/31, max(3, lx), max(3, ly))
	p := channel(float64(head24>>6&63)/31.5-1, float64(head16>>3&63)/63, 3, 3)
	q := channel(float64(head24>>12&63)/31.5-1, float64(head16>>9&63)/63, 3, 3)
	b = l - 2.0/3*p
	r = (3*l - b + q) / 2
	return r, r - q, b
}

func TestCoverThumbHash(t *testing.T) {
	folder := coverFolder(t)

	for _, size := range []image.Point{{600, 900}, {900, 600}, {80, 80}, {30, 900}, {900, 30}, {3, 2}} {
		saved := saveCover(t, folder, asPNG(t, sunset(size.X, size.Y)))
		hash := fromBase64(t, saved.ThumbHash)

		// 5 bytes in front, then 22 + 5 + 5 numbers of half a byte for a picture of 2:3.
		if size == (image.Point{600, 900}) && len(hash) != 21 {
			t.Errorf("%d bytes, want 21", len(hash))
		}

		for _, at := range [][2]float64{{0.5, 0.5}, {0.2, 0.2}, {0.8, 0.2}, {0.2, 0.8}, {0.8, 0.8}} {
			if size.X < 10 {
				break
			}

			r, g, b := thumbPixel(hash, at[0], at[1])
			want := []float64{40 + 200*at[1], 60 + 60*at[0], 160 - 120*at[1]}

			for i, got := range []float64{r * 255, g * 255, b * 255} {
				if math.Abs(got-want[i]) > 16 {
					t.Errorf("%v at %v: colour %d is %.0f, want about %.0f", size, at, i, got, want[i])
				}
			}
		}
	}

	r, g, b := thumbPixel(fromBase64(t, saveCover(t, folder, asPNG(t, oneColor(64, 96, color.NRGBA{17, 130, 201, 255}))).ThumbHash), 0.3, 0.6)
	wantNear(t, "one colour", color.NRGBA{uint8(r * 255), uint8(g * 255), uint8(b * 255), 255}, color.NRGBA{17, 130, 201, 255}, 6)
}

func TestCoverFiles(t *testing.T) {
	folder := coverFolder(t)
	data := asPNG(t, sunset(200, 300))
	saved := saveCover(t, folder, data)
	sum := sha256.Sum256(append([]byte("almagest cover 1\n"), data...))
	key := hex.EncodeToString(sum[:])[:32]
	storeWant(t, saved.Key, key)
	storeWant(t, coverFiles(t, folder), []string{key + "-160.jpg", key + "-320.jpg", key + "-640.jpg"})
	storeWant(t, filepath.Base(filepath.Dir(folder.Path(key, 320))), key[:2])
	old := time.Now().Add(-time.Hour).Truncate(time.Second)

	for _, width := range cover.Widths {
		storeOK(t, os.Chtimes(folder.Path(key, width), old, old))
	}

	// One copy is gone, and one is empty after a power cut. The third is fine and is not written again.
	storeOK(t, os.Remove(folder.Path(key, 160)))
	storeOK(t, os.WriteFile(folder.Path(key, 320), nil, 0o600))
	storeWant(t, saveCover(t, folder, data), saved)

	for i, width := range cover.Widths {
		info, err := os.Stat(folder.Path(key, width))
		storeOK(t, err)

		if info.Size() == 0 || info.ModTime().Equal(old) != (i == 2) {
			t.Errorf("copy %d has %d bytes from %v", width, info.Size(), info.ModTime())
		}
	}

	if other := saveCover(t, folder, asPNG(t, sunset(200, 301))); other.Key == key {
		t.Error("another picture has the same key")
	}
}

func TestCoverFolder(t *testing.T) {
	dir := testDir(t)

	for _, want := range []bool{false, true} {
		got, err := cover.Exists(dir)
		storeOK(t, err)
		storeWant(t, got, want)
		_, err = cover.Open(dir)
		storeOK(t, err)
	}

	info, err := os.Stat(filepath.Join(dir, "derived", "covers"))
	storeOK(t, err)
	storeWant(t, info.IsDir(), true)
	gone := filepath.Join(dir, "gone")

	if _, err := cover.Open(gone); err == nil {
		t.Error("a data folder that is not there was made")
	}

	if _, err := os.Stat(gone); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the data folder: %v, want that it is not there", err)
	}

	// A file stands where the folder has to be.
	blocked := testDir(t)
	storeOK(t, os.Mkdir(filepath.Join(blocked, "derived"), 0o700))
	storeOK(t, os.WriteFile(filepath.Join(blocked, "derived", "covers"), []byte("x"), 0o600))
	_, openErr := cover.Open(blocked)
	_, existsErr := cover.Exists(blocked)

	if openErr == nil && existsErr == nil {
		t.Error("a file was taken for the folder of the covers")
	}
}

// TestCoverDiskFails: an error of the disk is not the fault of the picture.
func TestCoverDiskFails(t *testing.T) {
	folder := coverFolder(t)
	data := asPNG(t, sunset(100, 150))
	key := saveCover(t, folder, data).Key
	sub := filepath.Dir(folder.Path(key, 160))
	storeOK(t, removeTestDir(sub, 5*time.Second))
	storeOK(t, os.WriteFile(sub, []byte("in the way"), 0o600))
	saved, err := folder.Save(t.Context(), data, bookfile.DefaultLimits())

	if err == nil || errors.Is(err, cover.ErrPicture) || saved != (cover.Cover{}) {
		t.Errorf("got %+v, %v, want an error of the disk", saved, err)
	}

	// The largest copy cannot get its name, because a folder has it. Nothing half done stays behind.
	storeOK(t, os.Remove(sub))
	storeOK(t, os.MkdirAll(filepath.Join(folder.Path(key, 640), "x"), 0o700))

	if _, err := folder.Save(t.Context(), data, bookfile.DefaultLimits()); err == nil || errors.Is(err, cover.ErrPicture) {
		t.Errorf("got %v, want an error of the disk", err)
	}

	for _, name := range coverFiles(t, folder) {
		if strings.HasPrefix(name, ".") {
			t.Errorf("%s was left behind", name)
		}
	}
}

func wantNoPicture(t *testing.T, folder *cover.Folder, name string, data []byte, limits bookfile.Limits) {
	t.Helper()

	if saved, err := folder.Save(t.Context(), data, limits); !errors.Is(err, cover.ErrPicture) || saved != (cover.Cover{}) {
		t.Errorf("%s: %+v, %v, want ErrPicture", name, saved, err)
	}
}

func TestCoverRefuses(t *testing.T) {
	folder := coverFolder(t)
	limits := bookfile.DefaultLimits()
	good := asPNG(t, sunset(100, 100))
	// huge says that it has 50,000 x 50,000 pixels. The sum behind the header is wrong then, so it is calculated again.
	huge := pngSize(good, 50_000, 50_000)
	widest := pngSize(good, math.MaxInt32, math.MaxInt32)

	for name, data := range map[string][]byte{
		"nothing": nil, "text": []byte("no picture"), "svg": []byte("<svg xmlns='http://www.w3.org/2000/svg'/>"), "only the first bytes": good[:8], "only the header": good[:33], "half": good[:len(good)/2],
		"2.5 thousand million pixels": huge, "as many as fit": widest, "tiff": []byte("II*\x00\x08\x00\x00\x00"), "only RIFF": []byte("RIFF\x04\x00\x00\x00WAVE"),
	} {
		wantNoPicture(t, folder, name, data, limits)
	}

	limits.Pixels = 100 * 100
	saveCoverWith(t, folder, good, limits)
	wantNoPicture(t, folder, "one column too many", asPNG(t, sunset(101, 100)), limits)

	limits = bookfile.DefaultLimits()
	limits.Picture = int64(len(good))
	saveCoverWith(t, folder, good, limits)
	wantNoPicture(t, folder, "one byte too many", append(bytes.Clone(good), 0), limits)
	limits = bookfile.DefaultLimits()

	// The first picture of this GIF is smaller than the screen that it is made for.
	part := image.NewPaletted(image.Rect(10, 10, 20, 20), []color.Color{color.Black, color.White})
	var moving bytes.Buffer
	storeOK(t, gif.EncodeAll(&moving, &gif.GIF{Image: []*image.Paletted{part}, Delay: []int{0}, Config: image.Config{Width: 100, Height: 100}}))
	wantNoPicture(t, folder, "a part of a GIF", moving.Bytes(), limits)

	// The frame of an extended WebP is larger than the size in front of it.
	lossy := fromBase64(t, webpLossy)
	extended := append([]byte("RIFF\x00\x00\x00\x00WEBPVP8X\x0a\x00\x00\x00\x00\x00\x00\x00\x04\x00\x00\x04\x00\x00"), lossy[12:]...)
	extended[4] = byte(len(extended) - 8)
	wantNoPicture(t, folder, "two sizes in a WebP", extended, limits)
	storeWant(t, len(coverFiles(t, folder)), 3)
}

func saveCoverWith(t *testing.T, folder *cover.Folder, data []byte, limits bookfile.Limits) {
	t.Helper()
	_, err := folder.Save(t.Context(), data, limits)
	storeOK(t, err)
}

// pngSize writes another size into a PNG. Its header has the length, "IHDR", width, height, 5 more bytes and a checksum of all but the length.
func pngSize(data []byte, width, height uint32) []byte {
	changed := bytes.Clone(data)

	for i := range 4 {
		changed[16+i] = byte(width >> (24 - 8*i))
		changed[20+i] = byte(height >> (24 - 8*i))
	}

	sum := crc32.ChecksumIEEE(changed[12:29])

	for i := range 4 {
		changed[29+i] = byte(sum >> (24 - 8*i))
	}

	return changed
}

// layeredJPEG is a grey JPEG with this many layers. Each layer has 40 bytes and says nothing, but in a picture of 4000 x 4000 pixels, the reader has to
// visit 250,000 small squares for it.
func layeredJPEG(side, layers int) []byte {
	var out bytes.Buffer
	out.WriteString("\xff\xd8")
	out.WriteString("\xff\xdb\x00\x43\x00" + strings.Repeat("\x01", 64))
	out.Write([]byte{0xff, 0xc2, 0, 11, 8, byte(side >> 8), byte(side), byte(side >> 8), byte(side), 1, 1, 0x11, 0})
	// One symbol with the code 0. For the second table it is E0: the next 14 bits say how many squares are empty.
	out.WriteString("\xff\xc4\x00\x14\x00\x01" + strings.Repeat("\x00", 15) + "\x00")
	out.WriteString("\xff\xc4\x00\x14\x10\x01" + strings.Repeat("\x00", 15) + "\xe0")
	// 16 times "0" and 14 bits with a small number. 16 x 16,384 is more than 250,000.
	layer := "\xff\xda\x00\x08\x01\x01\x00\x01\x01\x00" + strings.Repeat("\x00", 30)

	for range layers {
		out.WriteString(layer)
	}

	out.WriteString("\xff\xd9")
	return out.Bytes()
}

func TestCoverManyLayers(t *testing.T) {
	folder := coverFolder(t)
	saveCover(t, folder, layeredJPEG(4000, 1))
	limits := bookfile.DefaultLimits()
	limits.PictureTime = 200 * time.Millisecond
	many := layeredJPEG(4000, 100_000)
	start := time.Now()
	wantNoPicture(t, folder, "100,000 layers", many, limits)

	if passed := time.Since(start); passed > 20*time.Second {
		t.Errorf("it took %v", passed)
	}

	ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
	defer cancel()

	if _, err := folder.Save(ctx, many, bookfile.DefaultLimits()); !errors.Is(err, context.DeadlineExceeded) || errors.Is(err, cover.ErrPicture) {
		t.Errorf("after a stop from outside: %v", err)
	}
}

func TestCoverCancel(t *testing.T) {
	folder := coverFolder(t)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	if _, err := folder.Save(ctx, asPNG(t, sunset(50, 50)), bookfile.DefaultLimits()); !errors.Is(err, context.Canceled) || errors.Is(err, cover.ErrPicture) {
		t.Errorf("got %v, want context.Canceled", err)
	}

	storeWant(t, len(coverFiles(t, folder)), 0)
}

// TestCoverDamagedAnywhere changes single bytes and cuts the file. The picture may still be fine or not, but nothing else may happen.
func TestCoverDamagedAnywhere(t *testing.T) {
	folder := coverFolder(t)
	picture := sunset(40, 60)

	for name, data := range map[string][]byte{
		"png": asPNG(t, picture), "jpeg": asJPEG(t, picture), "gif": asGIF(t, picture), "webp": fromBase64(t, webpLossy), "webp lossless": fromBase64(t, webpLossless), "layers": layeredJPEG(64, 2),
	} {
		for i := 0; i < len(data); i += len(data)/60 + 1 {
			damaged := bytes.Clone(data)
			damaged[i] ^= 0x55

			for _, content := range [][]byte{damaged, data[:i]} {
				saved, err := folder.Save(t.Context(), content, bookfile.DefaultLimits())

				if err != nil && !errors.Is(err, cover.ErrPicture) || (err == nil) != (saved.Key != "") {
					t.Errorf("%s, place %d: %+v, %v", name, i, saved, err)
				}
			}
		}
	}
}

func TestIsPicture(t *testing.T) {
	one := oneColor(1, 1, color.Black)

	for _, data := range [][]byte{asPNG(t, one), asJPEG(t, one), asGIF(t, one), fromBase64(t, webpLossy)} {
		storeWant(t, bookfile.IsPicture(data), true)
	}

	for _, data := range []string{"", "RIFF", "RIFF....WAVE", "<html>", "GIF", "\x89PN", "\xff\xd8", "BM", "%PDF-1.7"} {
		if bookfile.IsPicture([]byte(data)) {
			t.Errorf("%q was taken for a picture", data)
		}
	}
}
