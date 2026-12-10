package screen

import (
	"bytes"
	"testing"
)

func TestNewBitmap(t *testing.T) {
	for _, tc := range []struct {
		name string
		f    PixelFormat
		in   []byte
		want []byte
	}{
		{"rgba", FormatRGBA, []byte{1, 2, 3, 4, 5, 6, 7, 8}, []byte{1, 2, 3, 4, 5, 6, 7, 8}},
		{"rgb", FormatRGB, []byte{1, 2, 3, 4, 5, 6}, []byte{1, 2, 3, 255, 4, 5, 6, 255}},
		{"gray alpha", FormatGrayAlpha, []byte{9, 10, 11, 12}, []byte{9, 9, 9, 10, 11, 11, 11, 12}},
		{"gray", FormatGray, []byte{7, 8}, []byte{7, 7, 7, 255, 8, 8, 8, 255}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := append([]byte(nil), tc.in...)
			b, err := NewBitmap(tc.f, 2, 1, src)
			if err != nil {
				t.Fatal(err)
			}
			if b.W != 2 || b.H != 1 || !bytes.Equal(b.Pix, tc.want) {
				t.Errorf("got %dx%d %v, want 2x1 %v", b.W, b.H, b.Pix, tc.want)
			}
			// The source is borrowed: the bitmap must not share it.
			src[0] = 99
			if b.Pix[0] == 99 {
				t.Error("bitmap shares the source pixels")
			}
		})
	}
}

func TestNewBitmapShort(t *testing.T) {
	if _, err := NewBitmap(FormatRGB, 2, 2, make([]byte, 11)); err == nil {
		t.Error("short pixels: no error")
	}
	if _, err := NewBitmap(FormatRGBA, 0, 2, nil); err == nil {
		t.Error("empty image: no error")
	}
}

func TestHasImagesBelowText(t *testing.T) {
	s := New(2, 2)
	if s.HasImagesBelowText() {
		t.Error("no images: true")
	}
	s.Images = []Image{{Layer: ImageAboveText}}
	if s.HasImagesBelowText() {
		t.Error("above text only: true")
	}
	s.Images = append(s.Images, Image{Layer: ImageBelowBackground})
	if !s.HasImagesBelowText() {
		t.Error("below background: false")
	}
}
