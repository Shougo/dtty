package kms

import (
	"errors"
	"fmt"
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
	t := Target{Connector: *conn, Mode: conn.Modes[0]}
	for _, m := range conn.Modes {
		if m.Preferred {
			t.Mode = m
			break
		}
	}
	crtc, err := chooseCRTC(res, conn)
	if err != nil {
		return Target{}, err
	}
	t.CRTC = crtc
	return t, nil
}

func chooseCRTC(res *Resources, conn *Connector) (uint32, error) {
	enc := func(id uint32) *Encoder {
		for i := range res.Encoders {
			if res.Encoders[i].ID == id {
				return &res.Encoders[i]
			}
		}
		return nil
	}
	if e := enc(conn.Encoder); e != nil && e.CRTC != 0 {
		return e.CRTC, nil
	}
	used := map[uint32]bool{}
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
