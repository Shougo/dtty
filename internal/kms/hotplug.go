package kms

/*
#cgo pkg-config: libudev
#include <libudev.h>
#include <stdlib.h>
#include <string.h>

// dtty_hotplug_read takes every pending uevent of the monitor and
// returns how many were DRM hotplugs (HOTPLUG=1).
static int dtty_hotplug_read(struct udev_monitor *mon) {
	int n = 0;
	struct udev_device *d;
	while ((d = udev_monitor_receive_device(mon)) != NULL) {
		const char *h = udev_device_get_property_value(d, "HOTPLUG");
		if (h != NULL && strcmp(h, "1") == 0)
			n++;
		udev_device_unref(d);
	}
	return n;
}
*/
import "C"

import (
	"errors"
	"fmt"
	"unsafe"
)

// hotplug tells when displays are plugged in or out: the kernel sends a
// "change" uevent with HOTPLUG=1 for the DRM device, which udev passes
// on.
type hotplug struct {
	udev *C.struct_udev
	mon  *C.struct_udev_monitor
}

func newHotplug() (*hotplug, error) {
	h := &hotplug{udev: C.udev_new()}
	if h.udev == nil {
		return nil, errors.New("udev_new failed")
	}
	name := C.CString("udev")
	h.mon = C.udev_monitor_new_from_netlink(h.udev, name)
	C.free(unsafe.Pointer(name))
	if h.mon == nil {
		h.close()
		return nil, errors.New("udev_monitor_new_from_netlink failed")
	}
	sub := C.CString("drm")
	rc := C.udev_monitor_filter_add_match_subsystem_devtype(h.mon, sub, nil)
	C.free(unsafe.Pointer(sub))
	if rc < 0 {
		h.close()
		return nil, fmt.Errorf("udev filter: %d", rc)
	}
	if rc := C.udev_monitor_enable_receiving(h.mon); rc < 0 {
		h.close()
		return nil, fmt.Errorf("udev monitor: %d", rc)
	}
	return h, nil
}

// Fd is the descriptor to poll.
func (h *hotplug) Fd() int { return int(C.udev_monitor_get_fd(h.mon)) }

// Read takes the pending uevents and reports whether a display may have
// been plugged in or out.
func (h *hotplug) Read() bool { return C.dtty_hotplug_read(h.mon) > 0 }

func (h *hotplug) close() {
	if h.mon != nil {
		C.udev_monitor_unref(h.mon)
		h.mon = nil
	}
	if h.udev != nil {
		C.udev_unref(h.udev)
		h.udev = nil
	}
}

// Rechoose picks where to show frames after a hotplug (decided
// 2026-12-18: follow a display that goes away, not one that comes).
// The current target stays while its connector is connected and still
// offers its mode. A connector still connected with another mode keeps
// being used, with its preferred mode. A connector gone is replaced by
// the one named by name, if connected, else the first connected.
// moved reports whether the target changed.
func Rechoose(res *Resources, cur Target, name string) (t Target, moved bool, err error) {
	for _, c := range res.Connectors {
		if c.ID != cur.Connector.ID || !c.Connected {
			continue
		}
		for _, m := range c.Modes {
			if m.W == cur.Mode.W && m.H == cur.Mode.H && m.Refresh == cur.Mode.Refresh {
				cur.Connector = c
				return cur, false, nil
			}
		}
		t, err := Choose(res, c.Name)
		return t, err == nil, err
	}
	if name != "" && name != cur.Connector.Name {
		if t, err := Choose(res, name); err == nil {
			return t, true, nil
		}
	}
	t, err = Choose(res, "")
	return t, err == nil, err
}
