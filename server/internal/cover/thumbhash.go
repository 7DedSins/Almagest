package cover

import (
	"encoding/base64"
	"image"
	"math"
)

// hashChannel holds the average, largest change and coefficients of a colour channel.
type hashChannel struct {
	dc, scale float64
	ac        []float64
}

// thumbHash uses Evan Wallace's ThumbHash algorithm for opaque pictures, github.com/evanw/thumbhash.
func thumbHash(img *image.RGBA) string {
	size := fit(img.Bounds().Size(), 100, 100)

	if size != img.Bounds().Size() {
		img = shrink(img, size.X, size.Y)
	}

	w, h := size.X, size.Y
	l, p, q := make([]float64, w*h), make([]float64, w*h), make([]float64, w*h)

	for i := range l {
		r := float64(img.Pix[4*i]) / 255
		g := float64(img.Pix[4*i+1]) / 255
		b := float64(img.Pix[4*i+2]) / 255
		l[i] = (r + g + b) / 3
		p[i] = (r+g)/2 - b
		q[i] = r - g
	}

	lx := max(1, int(math.Round(float64(7*w)/float64(max(w, h)))))
	ly := max(1, int(math.Round(float64(7*h)/float64(max(w, h)))))
	lc := encodeChannel(l, w, h, max(3, lx), max(3, ly))
	pc := encodeChannel(p, w, h, 3, 3)
	qc := encodeChannel(q, w, h, 3, 3)
	head24 := int(math.Round(63*lc.dc)) | int(math.Round(31.5+31.5*pc.dc))<<6 |
		int(math.Round(31.5+31.5*qc.dc))<<12 | int(math.Round(31*lc.scale))<<18
	shortSide := lx
	orientation := 0

	if w > h {
		shortSide = ly
		orientation = 1 << 15
	}

	head16 := shortSide | int(math.Round(63*pc.scale))<<3 | int(math.Round(63*qc.scale))<<9 | orientation

	data := []byte{byte(head24), byte(head24 >> 8), byte(head24 >> 16), byte(head16), byte(head16 >> 8)}
	low := true

	for _, channel := range []hashChannel{lc, pc, qc} {
		for _, value := range channel.ac {
			nibble := byte(math.Round(15 * value))

			if low {
				data = append(data, nibble)
			} else {
				data[len(data)-1] |= nibble << 4
			}

			low = !low
		}
	}

	return base64.StdEncoding.EncodeToString(data)
}

// encodeChannel measures the average and the cosine patterns that describe changes across the image.
func encodeChannel(values []float64, w, h, nx, ny int) hashChannel {
	var channel hashChannel
	xCos := make([]float64, nx*w)
	yCos := make([]float64, h)

	for cx := range nx {
		for x := range w {
			xCos[cx*w+x] = math.Cos(math.Pi / float64(w) * float64(cx) * (float64(x) + 0.5))
		}
	}

	for cy := range ny {
		for y := range h {
			yCos[y] = math.Cos(math.Pi / float64(h) * float64(cy) * (float64(y) + 0.5))
		}

		for cx := 0; cx*ny < nx*(ny-cy); cx++ {
			var sum float64

			for y, cosine := range yCos {
				for x := range w {
					sum += values[y*w+x] * xCos[cx*w+x] * cosine
				}
			}

			f := sum / float64(w*h)

			if cx == 0 && cy == 0 {
				channel.dc = f
			} else {
				channel.ac = append(channel.ac, f)
				channel.scale = max(channel.scale, math.Abs(f))
			}
		}
	}

	if channel.scale > 0 {
		for i, f := range channel.ac {
			channel.ac[i] = 0.5 + 0.5/channel.scale*f
		}
	}

	return channel
}
