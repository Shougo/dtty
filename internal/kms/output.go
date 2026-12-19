package kms

import (
	"errors"
	"fmt"
	"strings"
)

// Target is where dtty shows its frames: a connector, its mode and the
// CRTC that drives it.
type Target struct {
	Connector Connector
	Mode      Mode
	CRTC      uint32
}

// Choose picks the connector named name (as HDMI-A-1), or the first
// connected one when name is "", with its preferred mode (the first
// mode when none is marked), and a CRTC for it: the one it uses now, or
// the first free one that one of its encoders can drive. Other outputs
// are left alone.
func Choose(res *Resources, name string) (Target, error) {
	var conn *Connector
	for i := range res.Connectors {
		c := &res.Connectors[i]
		if name != "" && c.Name != name {
			continue
		}
		if !c.Connected || len(c.Modes) == 0 {
			if name != "" {
				return Target{}, fmt.Errorf("kms: %s is not connected", name)
			}
			continue
		}
		conn = c
		break
	}
	if conn == nil {
		if name != "" {
			return Target{}, fmt.Errorf("kms: no connector %s", name)
		}
		return Target{}, errors.New("kms: no connected display")
	}
	return chooseOn(res, conn, nil)
}

// chooseOn picks the preferred mode of conn (the first mode when none is
// marked) and a CRTC for it that is not in taken (the CRTCs of the
// other displays dtty shows frames on).
func chooseOn(res *Resources, conn *Connector, taken map[uint32]bool) (Target, error) {
	t := Target{Connector: *conn, Mode: conn.Modes[0]}
	for _, m := range conn.Modes {
		if m.Preferred {
			t.Mode = m
			break
		}
	}
	crtc, err := chooseCRTC(res, conn, taken)
	if err != nil {
		return Target{}, err
	}
	t.CRTC = crtc
	return t, nil
}

// ChooseAll picks a target on each connected display, in the order of
// Layout, each with a CRTC of its own. A display left without a CRTC
// (the device has fewer CRTCs than displays) is left out.
func ChooseAll(res *Resources) []Target {
	var ts []Target
	taken := map[uint32]bool{}
	for _, c := range Layout(res) {
		t, err := chooseOn(res, &c, taken)
		if err != nil {
			continue
		}
		taken[t.CRTC] = true
		ts = append(ts, t)
	}
	return ts
}

// Layout returns the connected displays that have modes, from left to
// right: the built-in panel (eDP, LVDS, DSI) first, as ntw places it,
// then the others in the device's order.
func Layout(res *Resources) []Connector {
	var in, out []Connector
	for _, c := range res.Connectors {
		if !c.Connected || len(c.Modes) == 0 {
			continue
		}
		if BuiltIn(c.Name) {
			in = append(in, c)
		} else {
			out = append(out, c)
		}
	}
	return append(in, out...)
}

// BuiltIn reports whether a connector name is a laptop's own panel.
func BuiltIn(name string) bool {
	for _, p := range []string{"eDP-", "LVDS-", "DSI-"} {
		if strings.HasPrefix(name, p) {
			return true
		}
	}
	return false
}

// chooseCRTC picks the CRTC conn uses now, else the first free one that
// one of its encoders can drive; never one in taken.
func chooseCRTC(res *Resources, conn *Connector, taken map[uint32]bool) (uint32, error) {
	enc := func(id uint32) *Encoder {
		for i := range res.Encoders {
			if res.Encoders[i].ID == id {
				return &res.Encoders[i]
			}
		}
		return nil
	}
	if e := enc(conn.Encoder); e != nil && e.CRTC != 0 && !taken[e.CRTC] {
		return e.CRTC, nil
	}
	used := map[uint32]bool{}
	for crtc := range taken {
		used[crtc] = true
	}
	for _, e := range res.Encoders {
		if e.CRTC != 0 {
			used[e.CRTC] = true
		}
	}
	for _, id := range conn.Encoders {
		e := enc(id)
		if e == nil {
			continue
		}
		for i, crtc := range res.CRTCs {
			if e.PossibleCRTCs&(1<<i) != 0 && !used[crtc] {
				return crtc, nil
			}
		}
	}
	return 0, fmt.Errorf("kms: no free CRTC for %s", conn.Name)
}
