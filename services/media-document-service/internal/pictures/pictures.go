// Package pictures makes smaller and marked copies of photographs and
// scanned pages.
package pictures

import (
	"bytes"
	"encoding/binary"
	"errors"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	_ "image/png" // reads PNG

	scale "golang.org/x/image/draw"
	"golang.org/x/image/font"
	"golang.org/x/image/font/basicfont"
	"golang.org/x/image/math/fixed"
	_ "golang.org/x/image/webp" // reads WebP
)

const (
	// maxPixels is the largest picture that is read into memory.
	maxPixels = 40_000_000
	quality   = 78
)

// Sizes are the longest side of each copy in pixels.
var Sizes = map[string]int{"THUMBNAIL": 320, "SMALL": 960, "LARGE": 2048}

// ErrUnreadable means that no copy can be made of this file.
var ErrUnreadable = errors.New("pictures: not a readable picture")

// Copy makes a JPEG whose longest side is at most longest. The copy has none
// of the original's camera data, so no place or device is passed on. A mark is
// drawn over the whole picture; it is limited to printable ASCII.
func Copy(original []byte, longest int, mark string) ([]byte, error) {
	head, _, err := image.DecodeConfig(bytes.NewReader(original))
	if err != nil || head.Width <= 0 || head.Height <= 0 || head.Width > maxPixels/head.Height {
		return nil, ErrUnreadable
	}
	in, _, err := image.Decode(bytes.NewReader(original))
	if err != nil {
		return nil, ErrUnreadable
	}
	b := in.Bounds()
	w, h := b.Dx(), b.Dy()
	if side := max(w, h); side > longest {
		w, h = max(1, w*longest/side), max(1, h*longest/side)
	}
	small := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.Draw(small, small.Bounds(), image.White, image.Point{}, draw.Src)
	scale.CatmullRom.Scale(small, small.Bounds(), in, b, draw.Over, nil)
	small = upright(small, orientation(original))
	if mark != "" {
		stamp(small, mark)
	}
	var out bytes.Buffer
	if err = jpeg.Encode(&out, small, &jpeg.Options{Quality: quality}); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

// upright turns a picture as its camera noted (EXIF orientation 1 to 8).
func upright(in *image.RGBA, o int) *image.RGBA {
	if o < 2 || o > 8 {
		return in
	}
	w, h := in.Bounds().Dx(), in.Bounds().Dy()
	out := image.NewRGBA(image.Rect(0, 0, w, h))
	if o >= 5 {
		out = image.NewRGBA(image.Rect(0, 0, h, w))
	}
	for y := range h {
		for x := range w {
			tx, ty := x, y
			switch o {
			case 2:
				tx = w - 1 - x
			case 3:
				tx, ty = w-1-x, h-1-y
			case 4:
				ty = h - 1 - y
			case 5:
				tx, ty = y, x
			case 6:
				tx, ty = h-1-y, x
			case 7:
				tx, ty = h-1-y, w-1-x
			case 8:
				tx, ty = y, w-1-x
			}
			out.SetRGBA(tx, ty, in.RGBAAt(x, y))
		}
	}
	return out
}

// orientation reads the EXIF orientation of a JPEG; 1 when there is none.
func orientation(b []byte) int {
	if len(b) < 4 || b[0] != 0xff || b[1] != 0xd8 {
		return 1
	}
	for i := 2; i+4 <= len(b) && b[i] == 0xff && b[i+1] != 0xda; {
		size := int(binary.BigEndian.Uint16(b[i+2:]))
		if size < 2 || i+2+size > len(b) {
			return 1
		}
		if part := b[i+4 : i+2+size]; b[i+1] == 0xe1 && bytes.HasPrefix(part, []byte("Exif\x00\x00")) {
			return tiffOrientation(part[6:])
		}
		i += 2 + size
	}
	return 1
}

func tiffOrientation(t []byte) int {
	if len(t) < 8 {
		return 1
	}
	var order binary.ByteOrder
	switch string(t[:2]) {
	case "II":
		order = binary.LittleEndian
	case "MM":
		order = binary.BigEndian
	default:
		return 1
	}
	at := uint64(order.Uint32(t[4:]))
	if at+2 > uint64(len(t)) {
		return 1
	}
	entries := t[at+2:]
	for n := int(order.Uint16(t[at:])); n > 0 && len(entries) >= 12; n, entries = n-1, entries[12:] {
		if order.Uint16(entries) == 0x0112 {
			return int(order.Uint16(entries[8:]))
		}
	}
	return 1
}

// stamp writes the mark in staggered lines over the whole picture, light with
// a dark edge, so that it shows on every background and cannot be cut off.
func stamp(img *image.RGBA, mark string) {
	face := basicfont.Face7x13
	text := []rune(mark)
	for i, r := range text {
		if r < ' ' || r > '~' {
			text[i] = '?'
		}
	}
	w, h := font.MeasureString(face, string(text)).Ceil()+2, face.Height+2
	line := image.NewAlpha(image.Rect(0, 0, w, h))
	d := font.Drawer{Dst: line, Src: image.Opaque, Face: face, Dot: fixed.P(1, 1+face.Ascent)}
	d.DrawString(string(text))

	size := img.Bounds().Size()
	// A line takes about four fifths of the width and stays readable.
	factor := max(1, size.X*4/5/w)
	big := image.NewAlpha(image.Rect(0, 0, w*factor, h*factor))
	scale.NearestNeighbor.Scale(big, big.Bounds(), line, line.Bounds(), draw.Src, nil)
	light, dark := image.NewUniform(color.NRGBA{255, 255, 255, 120}), image.NewUniform(color.NRGBA{0, 0, 0, 110})
	step := big.Bounds().Dy() * 5 / 2
	for row, y := 0, step/3; y < size.Y || row == 0; row, y = row+1, y+step {
		for x := -(row % 3) * big.Bounds().Dx() / 3; x < size.X; x += big.Bounds().Dx() + 4*factor {
			at := big.Bounds().Add(image.Pt(x, y))
			draw.DrawMask(img, at.Add(image.Pt(factor, factor)), dark, image.Point{}, big, image.Point{}, draw.Over)
			draw.DrawMask(img, at, light, image.Point{}, big, image.Point{}, draw.Over)
		}
	}
}
