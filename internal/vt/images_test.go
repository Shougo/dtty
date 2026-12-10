package vt

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"testing"

	"github.com/Shougo/dtty/internal/screen"
)

// kitty returns a Kitty graphics command with a base64 payload.
func kitty(control string, payload []byte) string {
	return fmt.Sprintf("\x1b_G%s;%s\x1b\\", control, base64.StdEncoding.EncodeToString(payload))
}

// imageTerm returns a 20x4 terminal with 10x20 pixel cells.
func imageTerm(t *testing.T) (*Terminal, *screen.Screen) {
	t.Helper()
	vt := newTerm(t, nil)
	if vt.imgIt == nil {
		t.Skip("libghostty without Kitty graphics")
	}
	if err := vt.Resize(20, 4, 10, 20); err != nil {
		t.Fatal(err)
	}
	return vt, screen.New(1, 1)
}

func syncImages(t *testing.T, vt *Terminal, s *screen.Screen) {
	t.Helper()
	if _, err := vt.Sync(s); err != nil {
		t.Fatal(err)
	}
}

func TestImageRGB(t *testing.T) {
	vt, s := imageTerm(t)
	// A 2x1 RGB image, red then green, placed at row 1, column 3.
	vt.Write([]byte("\x1b[2;4H" + kitty("a=T,q=2,f=24,s=2,v=1,i=7", []byte{255, 0, 0, 0, 255, 0})))
	syncImages(t, vt, s)
	if len(s.Images) != 1 {
		t.Fatalf("images = %+v", s.Images)
	}
	im := s.Images[0]
	if im.Layer != screen.ImageAboveText || im.X != 30 || im.Y != 20 ||
		im.W != 2 || im.H != 1 || im.SrcW != 2 || im.SrcH != 1 {
		t.Errorf("image = %+v", im)
	}
	want := []byte{255, 0, 0, 255, 0, 255, 0, 255}
	if im.Bitmap == nil || im.Bitmap.W != 2 || im.Bitmap.H != 1 || !bytes.Equal(im.Bitmap.Pix, want) {
		t.Errorf("bitmap = %+v, want 2x1 %v", im.Bitmap, want)
	}

	// Nothing changed: the list is not read again.
	gen := s.ImageGen
	syncImages(t, vt, s)
	if s.ImageGen != gen {
		t.Error("images read again without a change")
	}

	// Delete every image.
	vt.Write([]byte("\x1b_Ga=d,d=A,q=2\x1b\\"))
	syncImages(t, vt, s)
	if len(s.Images) != 0 || len(vt.bitmaps) != 0 {
		t.Errorf("after delete: images %+v, cached %d", s.Images, len(vt.bitmaps))
	}
}

func TestImagePNG(t *testing.T) {
	vt, s := imageTerm(t)
	img := image.NewNRGBA(image.Rect(0, 0, 3, 2))
	img.SetNRGBA(2, 1, color.NRGBA{1, 2, 3, 4})
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	// Scaled to 4x2 cells.
	vt.Write([]byte(kitty("a=T,q=2,f=100,i=1,c=4,r=2", buf.Bytes())))
	syncImages(t, vt, s)
	if len(s.Images) != 1 {
		t.Fatalf("images = %+v", s.Images)
	}
	im := s.Images[0]
	if im.W != 40 || im.H != 40 || im.SrcW != 3 || im.SrcH != 2 {
		t.Errorf("image = %+v", im)
	}
	b := im.Bitmap
	if b == nil || b.W != 3 || b.H != 2 || !bytes.Equal(b.Pix[(1*3+2)*4:], []byte{1, 2, 3, 4}) {
		t.Errorf("bitmap = %+v", b)
	}
}

func TestImageLayers(t *testing.T) {
	vt, s := imageTerm(t)
	pix := []byte{1, 2, 3}
	vt.Write([]byte(kitty("a=T,q=2,f=24,s=1,v=1,i=1,z=5", pix) +
		kitty("a=T,q=2,f=24,s=1,v=1,i=2,z=-1", pix) +
		kitty("a=T,q=2,f=24,s=1,v=1,i=3,z=-1073741825", pix) +
		kitty("a=T,q=2,f=24,s=1,v=1,i=4,z=1", pix)))
	syncImages(t, vt, s)
	var got []string
	for _, im := range s.Images {
		got = append(got, fmt.Sprintf("%d/%d", im.Layer, im.Z))
	}
	want := fmt.Sprint([]string{
		fmt.Sprintf("%d/%d", screen.ImageBelowBackground, -1073741825),
		fmt.Sprintf("%d/%d", screen.ImageBelowText, -1),
		fmt.Sprintf("%d/%d", screen.ImageAboveText, 1),
		fmt.Sprintf("%d/%d", screen.ImageAboveText, 5),
	})
	if fmt.Sprint(got) != want {
		t.Errorf("layer/z = %v, want %v", got, want)
	}
}

func TestImageScrollsWithText(t *testing.T) {
	vt, s := imageTerm(t)
	vt.Write([]byte("\x1b[3;1H" + kitty("a=T,q=2,f=24,s=1,v=1,i=1", []byte{1, 2, 3})))
	syncImages(t, vt, s)
	if len(s.Images) != 1 || s.Images[0].Y != 40 {
		t.Fatalf("images = %+v", s.Images)
	}
	// Two new lines at the bottom move it up two rows.
	vt.Write([]byte("\x1b[4;1H\n\n"))
	syncImages(t, vt, s)
	if len(s.Images) != 1 || s.Images[0].Y != 0 {
		t.Errorf("after scrolling: %+v", s.Images)
	}
}
