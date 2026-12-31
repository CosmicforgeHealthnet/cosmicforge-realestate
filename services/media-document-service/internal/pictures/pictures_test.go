package pictures

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"testing"
)

func photograph(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			c := color.RGBA{200, 200, 200, 255}
			if x < w/2 && y < h/2 { // the upper left quarter is red
				c = color.RGBA{220, 0, 0, 255}
			}
			img.SetRGBA(x, y, c)
		}
	}
	var out bytes.Buffer
	if err := jpeg.Encode(&out, img, nil); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

// turned adds the note of a camera that was held sideways, and its place.
func turned(b []byte, o byte) []byte {
	exif := append([]byte("Exif\x00\x00MM\x00\x2a\x00\x00\x00\x08\x00\x01\x01\x12\x00\x03\x00\x00\x00\x01\x00"), o, 0, 0)
	exif = append(exif, "GPS 6.5244 N"...)
	part := append([]byte{0xff, 0xe1, 0, byte(len(exif) + 2)}, exif...)
	return append(append([]byte{0xff, 0xd8}, part...), b[2:]...)
}

func read(t *testing.T, b []byte) image.Image {
	t.Helper()
	img, err := jpeg.Decode(bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	return img
}

func red(c color.Color) bool { r, g, _, _ := c.RGBA(); return r > 3*g }

func TestSmallCopies(t *testing.T) {
	big := photograph(t, 1600, 800)
	small, err := Copy(big, Sizes["THUMBNAIL"], "")
	if err != nil {
		t.Fatal(err)
	}
	if got := read(t, small).Bounds().Size(); got != image.Pt(320, 160) || len(small) >= len(big)/4 {
		t.Fatalf("%v, %d of %d bytes", got, len(small), len(big))
	}
	// A small picture is not blown up.
	if same, err := Copy(photograph(t, 100, 60), Sizes["SMALL"], ""); err != nil || read(t, same).Bounds().Dx() != 100 {
		t.Fatalf("%v", err)
	}
	// Orientation 6: turn clockwise, so the upper left goes to the upper right.
	side, err := Copy(turned(big, 6), Sizes["THUMBNAIL"], "")
	if err != nil {
		t.Fatal(err)
	}
	img := read(t, side)
	if img.Bounds().Size() != image.Pt(160, 320) || !red(img.At(140, 40)) || red(img.At(20, 40)) || bytes.Contains(side, []byte("GPS")) {
		t.Fatalf("not upright or still with camera data: %v", img.Bounds())
	}
}

func TestMarksCoverThePicture(t *testing.T) {
	page := image.NewRGBA(image.Rect(0, 0, 900, 1200))
	for i := range page.Pix {
		page.Pix[i] = 255
	}
	var file bytes.Buffer
	if err := png.Encode(&file, page); err != nil {
		t.Fatal(err)
	}
	out, err := Copy(file.Bytes(), Sizes["LARGE"], "Shared 2026-12-31 14:02 UTC / 8F3A21C0 / é")
	if err != nil {
		t.Fatal(err)
	}
	img := read(t, out)
	// Every part of the page has some of the mark.
	for y := 0; y < 1200; y += 300 {
		for x := 0; x < 900; x += 300 {
			found := false
			for dy := 0; dy < 300 && !found; dy++ {
				for dx := 0; dx < 300 && !found; dx++ {
					r, _, _, _ := img.At(x+dx, y+dy).RGBA()
					found = r < 0xe000
				}
			}
			if !found {
				t.Fatalf("no mark at %d,%d", x, y)
			}
		}
	}
}

func TestUnreadablePictures(t *testing.T) {
	bomb := []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\x0dIHDR\x00\x01\x00\x00\x00\x01\x00\x00\x08\x02\x00\x00\x00")
	for name, b := range map[string][]byte{"text": []byte("%PDF-1.7"), "empty": nil, "bomb": bomb, "cut": photograph(t, 400, 400)[:300]} {
		if _, err := Copy(b, 320, ""); !errors.Is(err, ErrUnreadable) {
			t.Errorf("%s: %v", name, err)
		}
	}
	for _, b := range [][]byte{nil, {0xff, 0xd8, 0xff, 0xe1, 0, 9}, turned(photograph(t, 8, 8), 6)[:30]} {
		if orientation(b) != 1 {
			t.Errorf("% x", b)
		}
	}
}
