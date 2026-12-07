package upload

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/jpeg"

	"golang.org/x/image/draw"
)

// A phone's photo lies as the sensor took it; which way up it was held is only a note in its
// Exif (the orientation). The PDF would show it on its side, so it is turned here — and made
// smaller when larger than a receipt needs, which keeps the mail and the storage light.

// maxSide is the longest side a photo keeps: a receipt stays readable, a 12-megapixel photo
// shrinks to a fraction.
const maxSide = 2400

// upright is the photo turned the way it was held and no larger than maxSide, as a JPEG; data
// itself when it needs neither — a PNG, a JPEG upright and small enough, or one not read.
func upright(data []byte) []byte {
	cfg, kind, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || kind != "jpeg" {
		return data
	}
	o := orientation(data)
	if (o < 2 || o > 8) && max(cfg.Width, cfg.Height) <= maxSide {
		return data
	}
	img, err := jpeg.Decode(bytes.NewReader(data))
	if err != nil {
		return data
	}
	out := orient(img, o)
	if b := out.Bounds(); max(b.Dx(), b.Dy()) > maxSide {
		w, h := b.Dx(), b.Dy()
		if w >= h {
			w, h = maxSide, h*maxSide/w
		} else {
			w, h = w*maxSide/h, maxSide
		}
		small := image.NewRGBA(image.Rect(0, 0, w, h))
		draw.CatmullRom.Scale(small, small.Bounds(), out, b, draw.Src, nil)
		out = small
	}
	var buf bytes.Buffer
	if jpeg.Encode(&buf, out, &jpeg.Options{Quality: 88}) != nil {
		return data
	}
	return buf.Bytes()
}

// orient is img turned and mirrored as Exif's orientation o says, upright then: 1 as it is, 3
// upside down, 6 a quarter turn clockwise, 8 anticlockwise, 2, 4, 5 and 7 mirrored besides.
func orient(img image.Image, o int) image.Image {
	if o < 2 || o > 8 {
		return img
	}
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	swap := o >= 5
	ow, oh := w, h
	if swap {
		ow, oh = h, w
	}
	out := image.NewRGBA(image.Rect(0, 0, ow, oh))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			var nx, ny int
			switch o {
			case 2:
				nx, ny = w-1-x, y
			case 3:
				nx, ny = w-1-x, h-1-y
			case 4:
				nx, ny = x, h-1-y
			case 5:
				nx, ny = y, x
			case 6:
				nx, ny = h-1-y, x
			case 7:
				nx, ny = h-1-y, w-1-x
			case 8:
				nx, ny = y, w-1-x
			}
			out.Set(nx, ny, img.At(b.Min.X+x, b.Min.Y+y))
		}
	}
	return out
}

// orientation is the Exif orientation of a JPEG, 1 to 8; 0 without one.
func orientation(data []byte) int {
	if len(data) < 4 || data[0] != 0xFF || data[1] != 0xD8 {
		return 0
	}
	for i := 2; i+4 <= len(data); {
		if data[i] != 0xFF {
			return 0
		}
		marker := data[i+1]
		if marker == 0xDA || marker == 0xD9 { // the image itself begins: no Exif before it
			return 0
		}
		size := int(binary.BigEndian.Uint16(data[i+2:]))
		if size < 2 || i+2+size > len(data) {
			return 0
		}
		seg := data[i+4 : i+2+size]
		if marker == 0xE1 && len(seg) > 14 && string(seg[:6]) == "Exif\x00\x00" {
			return exifOrientation(seg[6:])
		}
		i += 2 + size
	}
	return 0
}

// exifOrientation reads tag 0x0112 from the first directory of a TIFF block.
func exifOrientation(t []byte) int {
	var bo binary.ByteOrder
	switch string(t[:2]) {
	case "II":
		bo = binary.LittleEndian
	case "MM":
		bo = binary.BigEndian
	default:
		return 0
	}
	off := int(bo.Uint32(t[4:]))
	if off+2 > len(t) {
		return 0
	}
	n := int(bo.Uint16(t[off:]))
	for k := 0; k < n; k++ {
		e := off + 2 + 12*k
		if e+12 > len(t) {
			return 0
		}
		if bo.Uint16(t[e:]) == 0x0112 {
			return int(bo.Uint16(t[e+8:]))
		}
	}
	return 0
}
