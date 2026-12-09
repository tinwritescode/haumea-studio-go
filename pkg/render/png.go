package render

import (
	"image"
	"image/png"
	"os"
	"path/filepath"
)

// WriteRGBAPNG writes an RGBA8 buffer to a PNG file, creating parent directories.
func WriteRGBAPNG(path string, width, height int, rgba []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	img := &image.NRGBA{
		Pix:    rgba,
		Stride: width * 4,
		Rect:   image.Rect(0, 0, width, height),
	}
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	return png.Encode(f, img)
}
