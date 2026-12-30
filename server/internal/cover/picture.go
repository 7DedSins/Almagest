package cover

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/draw"
	_ "image/gif"
	_ "image/png"
	"io"
	"math"
	"runtime"

	_ "golang.org/x/image/webp"

	"github.com/7DedSins/Almagest/server/internal/bookfile"
)

// pictureReader checks the time before every read from the picture in memory.
type pictureReader struct {
	ctx context.Context
	io.Reader
}

// Read gives the decoder bytes only while its context is active.
func (r pictureReader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}

	return r.Reader.Read(p)
}

// largePicture is a number of pixels. Most covers have between 1 and 4 million, and cleaning up for each of them would only take time.
const largePicture = 4_000_000

// readPicture checks the size before the decoder can allocate pixels for it.
func readPicture(ctx context.Context, data []byte, limits bookfile.Limits) (img image.Image, err error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	if !bookfile.IsPicture(data) || int64(len(data)) > limits.Picture {
		return nil, fmt.Errorf("%w: type or file size", ErrPicture)
	}

	// A JPEG can have hundreds of thousands of layers. The decoder must stop asking for bytes when its time ends.
	deadline, cancel := context.WithTimeout(ctx, limits.PictureTime)
	defer cancel()
	defer func() {
		if recover() != nil {
			img, err = nil, fmt.Errorf("%w: decoder panic", ErrPicture)
		}

		if ctx.Err() != nil {
			img, err = nil, ctx.Err()
		} else if deadline.Err() != nil {
			img, err = nil, fmt.Errorf("%w: reading took too long", ErrPicture)
		}
	}()

	config, _, err := image.DecodeConfig(pictureReader{deadline, bytes.NewReader(data)})

	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrPicture, err)
	}

	if config.Width < 1 || config.Height < 1 || config.Width > limits.Pixels/config.Height {
		return nil, fmt.Errorf("%w: dimensions", ErrPicture)
	}

	// Go cleans up its memory only from time to time. Without this, what is left of one large picture is still there while the next one is read: 490 MB
	// instead of 260 MB for four pictures of 16 million pixels in a row.
	if config.Width*config.Height > largePicture {
		runtime.GC()
	}

	img, _, err = image.Decode(pictureReader{deadline, bytes.NewReader(data)})

	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrPicture, err)
	}

	if img.Bounds().Size() != image.Pt(config.Width, config.Height) {
		return nil, fmt.Errorf("%w: dimensions changed during decoding", ErrPicture)
	}

	return img, nil
}

// fit gives the closest whole-pixel size within the box and the original size.
func fit(size image.Point, width, height int) image.Point {
	scale := min(1.0, float64(width)/float64(size.X), float64(height)/float64(size.Y))
	return image.Pt(max(1, int(math.Round(float64(size.X)*scale))), max(1, int(math.Round(float64(size.Y)*scale))))
}

// shrink averages the area of each output pixel and puts transparent parts on white.
func shrink(img image.Image, width, height int) *image.RGBA {
	bounds := img.Bounds()
	oldWidth, oldHeight := int64(bounds.Dx()), int64(bounds.Dy())
	newWidth, newHeight := int64(width), int64(height)
	out := image.NewRGBA(image.Rect(0, 0, width, height))
	row := image.NewRGBA(image.Rect(0, 0, bounds.Dx(), 1))
	horizontal := make([]float64, 3*width)
	vertical := make([]float64, 3*width)
	area := float64(oldWidth * oldHeight)

	for y := int64(0); y < oldHeight; y++ {
		draw.Draw(row, row.Bounds(), image.White, image.Point{}, draw.Src)
		draw.Draw(row, row.Bounds(), img, bounds.Min.Add(image.Pt(0, int(y))), draw.Over)
		averageRow(row.Pix, horizontal, oldWidth, newWidth)

		// In these units an old row has height newHeight, and an output row has height oldHeight.
		for start, end := y*newHeight, (y+1)*newHeight; start < end; {
			target := start / oldHeight
			edge := (target + 1) * oldHeight
			stop := min(edge, end)
			weight := float64(stop - start)

			for i, value := range horizontal {
				vertical[i] += weight * value
			}

			if stop == edge {
				pixels := out.Pix[int(target)*out.Stride:]

				for x := range width {
					pixels[4*x] = byte(math.Round(vertical[3*x] / area))
					pixels[4*x+1] = byte(math.Round(vertical[3*x+1] / area))
					pixels[4*x+2] = byte(math.Round(vertical[3*x+2] / area))
					pixels[4*x+3] = 255
				}

				clear(vertical)
			}

			start = stop
		}
	}

	return out
}

// averageRow adds the part of each source pixel that falls within each output pixel.
func averageRow(pixels []byte, sums []float64, oldWidth, newWidth int64) {
	clear(sums)

	for x := int64(0); x < oldWidth; x++ {
		for start, end := x*newWidth, (x+1)*newWidth; start < end; {
			target := start / oldWidth
			stop := min(end, (target+1)*oldWidth)
			weight := float64(stop - start)
			sums[3*target] += weight * float64(pixels[4*x])
			sums[3*target+1] += weight * float64(pixels[4*x+1])
			sums[3*target+2] += weight * float64(pixels[4*x+2])
			start = stop
		}
	}
}
