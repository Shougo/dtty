package kms

import (
	"strings"
	"testing"
)

func hotplugRes() *Resources {
	m1080 := Mode{W: 1920, H: 1080, Refresh: 60, Preferred: true}
	m720 := Mode{W: 1280, H: 720, Refresh: 60, Preferred: true}
	return &Resources{
		CRTCs: []uint32{40, 41},
		Connectors: []Connector{
			{ID: 2, Name: "HDMI-A-1", Connected: true, Modes: []Mode{m1080}, Encoder: 10, Encoders: []uint32{10}, MMWidth: 600},
			{ID: 3, Name: "eDP-1", Connected: true, Modes: []Mode{m720}, Encoders: []uint32{11}, MMWidth: 310},
		},
		Encoders: []Encoder{
			{ID: 10, CRTC: 40, PossibleCRTCs: 0b11},
			{ID: 11, PossibleCRTCs: 0b11},
		},
	}
}

func TestRechoose(t *testing.T) {
	res := hotplugRes()
	cur, err := Choose(res, "HDMI-A-1")
	if err != nil {
		t.Fatal(err)
	}

	// Another display came: stay (decided 2026-12-18).
	if got, moved, err := Rechoose(res, cur, ""); err != nil || moved || got.Connector.ID != 2 {
		t.Fatalf("nothing changed: %v moved %v err %v", got.Connector.Name, moved, err)
	}

	// The display in use is unplugged: move to the one left.
	res.Connectors[0].Connected = false
	res.Connectors[0].Modes = nil
	got, moved, err := Rechoose(res, cur, "")
	if err != nil || !moved || got.Connector.Name != "eDP-1" || got.Mode.W != 1280 {
		t.Fatalf("unplugged: %s %v moved %v err %v", got.Connector.Name, got.Mode, moved, err)
	}

	// Another display on the same connector, without the old mode:
	// stay on it, in its preferred mode.
	res = hotplugRes()
	res.Connectors[0].Modes = []Mode{{W: 2560, H: 1440, Refresh: 60, Preferred: true}}
	got, moved, err = Rechoose(res, cur, "")
	if err != nil || !moved || got.Connector.ID != 2 || got.Mode.W != 2560 || got.CRTC != 40 {
		t.Fatalf("new mode: %s %v CRTC %d moved %v err %v", got.Connector.Name, got.Mode, got.CRTC, moved, err)
	}

	// Nothing connected: an error, and the caller keeps what it has.
	res = hotplugRes()
	for i := range res.Connectors {
		res.Connectors[i].Connected = false
	}
	if _, _, err := Rechoose(res, cur, ""); err == nil {
		t.Fatal("chose a display with none connected")
	}
}

func TestRechooseNamed(t *testing.T) {
	res := hotplugRes()
	res.Connectors = append(res.Connectors, Connector{ID: 4, Name: "DP-1", Connected: true,
		Modes: []Mode{{W: 800, H: 600, Refresh: 60}}, Encoders: []uint32{11}})
	cur, _ := Choose(res, "HDMI-A-1")
	res.Connectors[0].Connected = false
	// kms.output names DP-1: it is preferred to the first connected.
	got, moved, err := Rechoose(res, cur, "DP-1")
	if err != nil || !moved || got.Connector.Name != "DP-1" {
		t.Fatalf("named: %s moved %v err %v", got.Connector.Name, moved, err)
	}
}

// TestMoveTo: after the display goes away, the next frame is a mode
// set on the new connector and the grid fits its size.
func TestMoveTo(t *testing.T) {
	c, d := testConsole(t, "one")
	res := hotplugRes()
	ts, _ := c.targets(res) // HDMI-A-1
	var made []string
	c.newOutput = func(w, h int) (Output, error) {
		made = append(made, itoa(w)+"x"+itoa(h))
		return &fakeOutput{}, nil
	}
	c.startHeads(ts)
	h := c.heads[0]
	startUI(t, h, "sh", "-c", "sleep 5")
	made = nil
	res.Connectors[0].Connected = false
	c.reconcile(res)
	if !pump(h) {
		t.Fatal("no frame asked for")
	}
	if h.target.Connector.Name != "eDP-1" || strings.Join(made, ",") != "1280x720" {
		t.Fatalf("target %s, outputs %v", h.target.Connector.Name, made)
	}
	if w, ht := h.u.PixelSize(); w != 1280 || ht != 720 {
		t.Errorf("UI size %dx%d", w, ht)
	}
	d.calls = nil
	h.Present()
	if len(d.calls) != 1 || d.calls[0] != "modeset 41" {
		t.Errorf("calls %v, want a mode set on CRTC 41", d.calls)
	}
}

func itoa(n int) string {
	s := ""
	for {
		s = string(rune('0'+n%10)) + s
		n /= 10
		if n == 0 {
			return s
		}
	}
}

func TestHotplugMonitor(t *testing.T) {
	h, err := newHotplug()
	if err != nil {
		t.Skipf("no udev monitor: %v", err)
	}
	defer h.close()
	if h.Fd() < 0 {
		t.Fatalf("fd %d", h.Fd())
	}
	if h.Read() {
		t.Error("a hotplug with no event")
	}
}

func TestChooseAll(t *testing.T) {
	res := hotplugRes()
	ts := ChooseAll(res)
	// The built-in panel first, though the device lists it second; each
	// display with a CRTC of its own (HDMI keeps the one it has).
	if len(ts) != 2 || ts[0].Connector.Name != "eDP-1" || ts[1].Connector.Name != "HDMI-A-1" {
		t.Fatalf("targets %+v", ts)
	}
	if ts[0].CRTC != 41 || ts[1].CRTC != 40 {
		t.Fatalf("CRTCs %d %d, want 41 40", ts[0].CRTC, ts[1].CRTC)
	}

	// One CRTC for two displays: the second is left out.
	res.CRTCs = res.CRTCs[:1]
	res.Encoders[0].PossibleCRTCs, res.Encoders[1].PossibleCRTCs = 1, 1
	if ts := ChooseAll(res); len(ts) != 1 {
		t.Fatalf("one CRTC gave %d targets", len(ts))
	}

	// Nothing connected: none.
	res = hotplugRes()
	for i := range res.Connectors {
		res.Connectors[i].Connected = false
	}
	if ts := ChooseAll(res); len(ts) != 0 {
		t.Fatalf("no display gave %d targets", len(ts))
	}
}

func TestChooseOnTaken(t *testing.T) {
	res := hotplugRes()
	// HDMI's CRTC belongs to another display of dtty: it gets the other.
	got, err := chooseOn(res, &res.Connectors[0], map[uint32]bool{40: true})
	if err != nil || got.CRTC != 41 {
		t.Fatalf("CRTC %d err %v, want 41", got.CRTC, err)
	}
	if _, err := chooseOn(res, &res.Connectors[0], map[uint32]bool{40: true, 41: true}); err == nil {
		t.Fatal("chose a CRTC with every one taken")
	}
}
