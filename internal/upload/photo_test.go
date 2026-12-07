package upload

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/jpeg"
	"testing"
)

// withOrientation is a JPEG of img carrying Exif orientation o, as a phone writes it.
func withOrientation(t *testing.T, img image.Image, o uint16) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 95}); err != nil {
		t.Fatal(err)
	}
	tiff := []byte("MM\x00\x2a\x00\x00\x00\x08")
	tiff = binary.BigEndian.AppendUint16(tiff, 1)           // one entry
	tiff = append(tiff, 0x01, 0x12, 0x00, 0x03, 0, 0, 0, 1) // orientation, SHORT, 1
	tiff = binary.BigEndian.AppendUint16(tiff, o)           // its value
	tiff = append(tiff, 0, 0, 0, 0, 0, 0)                   // padding, no next IFD
	seg := append([]byte("Exif\x00\x00"), tiff...)
	app1 := append([]byte{0xFF, 0xE1}, binary.BigEndian.AppendUint16(nil, uint16(len(seg)+2))...)
	app1 = append(app1, seg...)
	data := buf.Bytes()
	return append(append(append([]byte{}, data[:2]...), app1...), data[2:]...)
}

// A photo held upright, its sensor lying: 40 wide, 20 high, the left half red. Orientation 6
// turns it a quarter clockwise: 20 wide, 40 high, red on top.
func TestUpright(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 40, 20))
	for y := 0; y < 20; y++ {
		for x := 0; x < 40; x++ {
			c := color.RGBA{0, 0, 255, 255}
			if x < 20 {
				c = color.RGBA{255, 0, 0, 255}
			}
			img.Set(x, y, c)
		}
	}
	data := withOrientation(t, img, 6)
	if o := orientation(data); o != 6 {
		t.Fatalf("orientation %d, want 6", o)
	}
	got, err := jpeg.Decode(bytes.NewReader(upright(data)))
	if err != nil {
		t.Fatal(err)
	}
	if b := got.Bounds(); b.Dx() != 20 || b.Dy() != 40 {
		t.Fatalf("turned to %v, want 20×40", b)
	}
	if r, _, bl, _ := got.At(10, 5).RGBA(); r>>8 < 200 || bl>>8 > 60 {
		t.Errorf("top not red: %d %d", r>>8, bl>>8)
	}
	if r, _, bl, _ := got.At(10, 35).RGBA(); bl>>8 < 200 || r>>8 > 60 {
		t.Errorf("bottom not blue: %d %d", r>>8, bl>>8)
	}
	// Upright already and small: as it came.
	plain := withOrientation(t, img, 1)
	if !bytes.Equal(upright(plain), plain) {
		t.Error("an upright photo changed")
	}
	// Too large: made smaller, the proportions kept.
	big := image.NewRGBA(image.Rect(0, 0, 4000, 3000))
	got, err = jpeg.Decode(bytes.NewReader(upright(withOrientation(t, big, 1))))
	if err != nil {
		t.Fatal(err)
	}
	if b := got.Bounds(); b.Dx() != 2400 || b.Dy() != 1800 {
		t.Errorf("made %v, want 2400×1800", b)
	}
}
