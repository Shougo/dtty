package kms

import (
	"encoding/binary"
	"slices"
	"testing"
	"unsafe"
)

// The size in each ioctl number (from the kernel headers) must be the
// size of the Go structure passed with it.
func TestIoctlSizes(t *testing.T) {
	for _, tc := range []struct {
		name string
		req  uintptr
		size uintptr
	}{
		{"GET_CAP", ioctlGetCap, unsafe.Sizeof(getCap{})},
		{"MODE_GETRESOURCES", ioctlGetResources, unsafe.Sizeof(cardRes{})},
		{"MODE_GETCRTC", ioctlGetCRTC, unsafe.Sizeof(modeCRTC{})},
		{"MODE_SETCRTC", ioctlSetCRTC, unsafe.Sizeof(modeCRTC{})},
		{"MODE_GETENCODER", ioctlGetEncoder, unsafe.Sizeof(getEncoder{})},
		{"MODE_GETCONNECTOR", ioctlGetConnector, unsafe.Sizeof(getConnector{})},
		{"MODE_ADDFB", ioctlAddFB, unsafe.Sizeof(fbCmd{})},
		{"MODE_RMFB", ioctlRmFB, unsafe.Sizeof(uint32(0))},
		{"MODE_PAGE_FLIP", ioctlPageFlip, unsafe.Sizeof(pageFlip{})},
		{"MODE_CURSOR", ioctlCursor, unsafe.Sizeof(modeCursor{})},
		{"MODE_DIRTYFB", ioctlDirtyFB, unsafe.Sizeof(fbDirty{})},
		{"MODE_CREATE_DUMB", ioctlCreateDumb, unsafe.Sizeof(createDumb{})},
		{"MODE_MAP_DUMB", ioctlMapDumb, unsafe.Sizeof(mapDumb{})},
		{"MODE_DESTROY_DUMB", ioctlDestroyDumb, unsafe.Sizeof(uint32(0))},
	} {
		if got := tc.req >> 16 & 0x3fff; got != tc.size {
			t.Errorf("%s: ioctl size %d, Go struct %d", tc.name, got, tc.size)
		}
	}
	// The sizes the kernel headers give (sizeof in C).
	if s := unsafe.Sizeof(modeInfo{}); s != 68 {
		t.Errorf("drm_mode_modeinfo: %d bytes, want 68", s)
	}
	if s := unsafe.Sizeof(clipRect{}); s != 8 {
		t.Errorf("drm_clip_rect: %d bytes, want 8", s)
	}
}

func TestConnectorName(t *testing.T) {
	for _, tc := range []struct {
		typ, id uint32
		want    string
	}{
		{11, 1, "HDMI-A-1"},
		{14, 1, "eDP-1"},
		{10, 2, "DP-2"},
		{15, 1, "Virtual-1"},
		{99, 1, "Unknown-1"},
	} {
		if got := connectorName(tc.typ, tc.id); got != tc.want {
			t.Errorf("connectorName(%d, %d) = %s, want %s", tc.typ, tc.id, got, tc.want)
		}
	}
}

func TestParseEvents(t *testing.T) {
	ev := func(typ uint32, n int, crtc uint64) []byte {
		b := make([]byte, n)
		binary.NativeEndian.PutUint32(b[0:], typ)
		binary.NativeEndian.PutUint32(b[4:], uint32(n))
		if n >= 16 {
			binary.NativeEndian.PutUint64(b[8:], crtc)
		}
		return b
	}
	var b []byte
	b = append(b, ev(eventFlipComplete, 32, 40)...)
	b = append(b, ev(1, 32, 99)...) // a vblank event
	b = append(b, ev(eventFlipComplete, 32, 41)...)
	b = append(b, 1, 2, 3) // a cut-off header
	if got := parseEvents(b); !slices.Equal(got, []uint32{40, 41}) {
		t.Fatalf("parseEvents = %v, want [40 41]", got)
	}
	bad := ev(eventFlipComplete, 8, 0)
	binary.NativeEndian.PutUint32(bad[4:], 4) // shorter than its header
	if got := parseEvents(bad); len(got) != 0 {
		t.Fatalf("event with a bad length counted: %v", got)
	}
}

func TestDPI(t *testing.T) {
	for _, tc := range []struct {
		px, mm int
		want   float64
	}{
		{1920, 508, 96},      // a 24" 1080p monitor
		{2880, 302, 242.226}, // a 13.5" laptop panel at 3:2
		{1920, 0, 96},        // unknown size
		{1024, 1, 96},        // made-up size
		{1920, 1600, 96},     // a projector's claim
	} {
		if got := DPI(tc.px, tc.mm); got < tc.want-0.01 || got > tc.want+0.01 {
			t.Errorf("DPI(%d, %d) = %.3f, want %.3f", tc.px, tc.mm, got, tc.want)
		}
	}
}

func TestChoose(t *testing.T) {
	m1080 := Mode{W: 1920, H: 1080, Refresh: 60, Preferred: true}
	m720 := Mode{W: 1280, H: 720, Refresh: 60}
	res := &Resources{
		CRTCs: []uint32{40, 41},
		Connectors: []Connector{
			{ID: 1, Name: "DP-1", Connected: false},
			{ID: 2, Name: "HDMI-A-1", Connected: true, Modes: []Mode{m720, m1080}, Encoders: []uint32{10}},
			{ID: 3, Name: "eDP-1", Connected: true, Modes: []Mode{m720}, Encoder: 11, Encoders: []uint32{11}},
		},
		Encoders: []Encoder{
			{ID: 10, PossibleCRTCs: 0b11},
			{ID: 11, CRTC: 40, PossibleCRTCs: 0b11},
		},
	}
	// The first connected connector, its preferred mode, and the CRTC
	// that eDP-1 does not use.
	got, err := Choose(res, "")
	if err != nil {
		t.Fatal(err)
	}
	if got.Connector.Name != "HDMI-A-1" || got.Mode != m1080 || got.CRTC != 41 {
		t.Fatalf("Choose: %s %v CRTC %d", got.Connector.Name, got.Mode, got.CRTC)
	}
	// By name: the CRTC it uses now; no preferred mode, the first.
	got, err = Choose(res, "eDP-1")
	if err != nil {
		t.Fatal(err)
	}
	if got.Connector.ID != 3 || got.Mode != m720 || got.CRTC != 40 {
		t.Fatalf("Choose eDP-1: %d %v CRTC %d", got.Connector.ID, got.Mode, got.CRTC)
	}
	if _, err := Choose(res, "DP-1"); err == nil {
		t.Fatal("chose a disconnected connector")
	}
	if _, err := Choose(res, "HDMI-A-2"); err == nil {
		t.Fatal("chose a missing connector")
	}
	// Both CRTCs taken.
	res.Encoders[0].CRTC = 41
	res.Connectors[1].Encoder = 0
	res.Encoders = append(res.Encoders, Encoder{ID: 12, CRTC: 41})
	res.Encoders[0].CRTC = 0
	if _, err := Choose(res, ""); err == nil {
		t.Fatal("chose a CRTC in use")
	}
}
