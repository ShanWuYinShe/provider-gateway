//go:build darwin

package main

import (
	"bytes"
	"image/color"
	"image/png"
	"testing"
)

func TestTrayTemplateIconUsesMenuBarCanvas(t *testing.T) {
	img, err := png.Decode(bytes.NewReader(trayTemplateIcon))
	if err != nil {
		t.Fatalf("decode tray template icon: %v", err)
	}
	bounds := img.Bounds()
	if bounds.Dx() != 64 || bounds.Dy() != 64 {
		t.Fatalf("tray template icon size = %dx%d, want 64x64", bounds.Dx(), bounds.Dy())
	}

	minX, minY := bounds.Max.X, bounds.Max.Y
	maxX, maxY := 0, 0
	for y := bounds.Min.Y; y < bounds.Max.Y; y++ {
		for x := bounds.Min.X; x < bounds.Max.X; x++ {
			pixel := color.NRGBAModel.Convert(img.At(x, y)).(color.NRGBA)
			if pixel.A == 0 {
				continue
			}
			if pixel.R != 0 || pixel.G != 0 || pixel.B != 0 {
				t.Fatalf("tray template pixel (%d,%d) is not black: %#v", x, y, pixel)
			}
			if x < minX {
				minX = x
			}
			if y < minY {
				minY = y
			}
			if x > maxX {
				maxX = x
			}
			if y > maxY {
				maxY = y
			}
		}
	}

	width, height := maxX-minX+1, maxY-minY+1
	if width < 54 || height < 44 {
		t.Fatalf("tray template artwork bounds = %dx%d, want a compact menu bar glyph filling most of the canvas", width, height)
	}
	if minX < 2 || minY < 2 || bounds.Max.X-(maxX+1) < 2 || bounds.Max.Y-(maxY+1) < 2 {
		t.Fatalf("tray template artwork touches or nearly touches canvas edge: (%d,%d)-(%d,%d)", minX, minY, maxX, maxY)
	}
}
