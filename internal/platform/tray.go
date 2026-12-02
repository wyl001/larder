package platform

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"runtime"
)

// TrayIcon returns a PNG the tray can show: black on transparent for macOS,
// which tints a template icon to match the menu bar, and a blue bookmark
// elsewhere, so it stays visible on both light and dark taskbars. The shape
// is a card with a V cut out of its bottom edge, legible at 16 points.
func TrayIcon() []byte {
	const size = 32
	const top, bottom, left, right = 5, 28, 8, 24
	const middle = (left + right) / 2
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	ink := color.NRGBA{R: 79, G: 124, B: 255, A: 255}
	if runtime.GOOS == "darwin" {
		ink = color.NRGBA{A: 255}
	}
	for y := top; y < bottom; y++ {
		for x := left; x < right; x++ {
			// The notch: from the row the V starts, its gap widens as it
			// reaches the bottom edge.
			if half := y - (bottom - 7); half > 0 && abs(x-middle) < half {
				continue
			}
			img.SetNRGBA(x, y, ink)
		}
	}
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		return nil
	}
	return b.Bytes()
}

func abs(v int) int {
	if v < 0 {
		return -v
	}
	return v
}
