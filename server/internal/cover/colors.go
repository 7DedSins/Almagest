package cover

import (
	"fmt"
	"image"
	"math"
)

// colorBox collects the weight, count and colour sums for one group of similar pixels.
type colorBox struct {
	weight, count int64
	r, g, b       int64
}

// palette gives the strongest colour, a quieter shade and the text colour.
func palette(img *image.RGBA) string {
	var boxes [1 << 12]colorBox

	for i := 0; i < len(img.Pix); i += 4 {
		r, g, b := int64(img.Pix[i]), int64(img.Pix[i+1]), int64(img.Pix[i+2])
		box := &boxes[(r>>4)<<8|(g>>4)<<4|b>>4]
		// Every weight is multiplied by 255 so equal sums compare exactly.
		box.weight += 255 + 8*(max(r, g, b)-min(r, g, b))
		box.count++
		box.r += r
		box.g += g
		box.b += b
	}

	best := boxes[0]

	for _, box := range boxes[1:] {
		if box.weight > best.weight {
			best = box
		}
	}

	r := float64((best.r + best.count/2) / best.count)
	g := float64((best.g + best.count/2) / best.count)
	b := float64((best.b + best.count/2) / best.count)
	grey := 0.299*r + 0.587*g + 0.114*b
	quietR := int(math.Round(0.4*r + 0.6*grey))
	quietG := int(math.Round(0.4*g + 0.6*grey))
	quietB := int(math.Round(0.4*b + 0.6*grey))
	luminance := 0.2126*linear(r) + 0.7152*linear(g) + 0.0722*linear(b)
	text := "#ffffff"

	if (luminance+0.05)/0.05 > 1.05/(luminance+0.05) {
		text = "#000000"
	}

	return fmt.Sprintf("#%02x%02x%02x #%02x%02x%02x %s", int(r), int(g), int(b), quietR, quietG, quietB, text)
}

// linear turns an sRGB channel into the linear value used for WCAG contrast.
func linear(value float64) float64 {
	value /= 255

	if value <= 0.04045 {
		return value / 12.92
	}

	return math.Pow((value+0.055)/1.055, 2.4)
}
