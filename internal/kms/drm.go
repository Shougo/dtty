// Package kms is dtty's front end for the Linux VT: it draws with KMS
// (kernel mode setting) and reads input with libinput, under a seat
// that logind or seatd manages (see docs/vt-design.md, stage 1).
package kms

import (
	"errors"
	"fmt"
	"image"
	"runtime"
	"syscall"
	"unsafe"
)

// DRM ioctls and structures, from the kernel's drm.h and drm_mode.h.
// They are a stable kernel interface; drm_test.go checks the sizes the
// ioctl numbers encode. Plain ioctls keep libdrm out of the binary.
const (
	ioctlGetCap        = 0xc010640c
	ioctlGetResources  = 0xc04064a0
	ioctlGetCRTC       = 0xc06864a1
	ioctlSetCRTC       = 0xc06864a2
	ioctlGetEncoder    = 0xc01464a6
	ioctlGetConnector  = 0xc05064a7
	ioctlAddFB         = 0xc01c64ae
	ioctlRmFB          = 0xc00464af
	ioctlPageFlip      = 0xc01864b0
	ioctlDirtyFB       = 0xc01864b1
	ioctlCreateDumb    = 0xc02064b2
	ioctlMapDumb       = 0xc01064b3
	ioctlDestroyDumb   = 0xc00464b4
	ioctlCursor        = 0xc01c64a3
	capDumbBuffer      = 1
	eventFlipComplete  = 2
	pageFlipEvent      = 1
	modeTypePreferred  = 1 << 3
	connectorConnected = 1
)

type cardRes struct {
	fbs, crtcs, connectors, encoders                     uint64
	countFBs, countCRTCs, countConnectors, countEncoders uint32
	minW, maxW, minH, maxH                               uint32
}

// modeInfo is struct drm_mode_modeinfo.
type modeInfo struct {
	Clock                                         uint32
	HDisplay, HSyncStart, HSyncEnd, HTotal, HSkew uint16
	VDisplay, VSyncStart, VSyncEnd, VTotal, VScan uint16
	VRefresh                                      uint32
	Flags                                         uint32
	Type                                          uint32
	Name                                          [32]byte
}

type modeCRTC struct {
	setConnectors  uint64
	countConnector uint32
	crtcID         uint32
	fbID           uint32
	x, y           uint32
	gammaSize      uint32
	modeValid      uint32
	mode           modeInfo
}

type getEncoder struct {
	encoderID, encoderType, crtcID, possibleCRTCs, possibleClones uint32
}

type getConnector struct {
	encoders, modes, props, propValues            uint64
	countModes, countProps, countEncoders         uint32
	encoderID, connectorID, connType, connTypeID  uint32
	connection, mmWidth, mmHeight, subpixel, pad_ uint32
}

type fbCmd struct {
	fbID, width, height, pitch, bpp, depth, handle uint32
}

type pageFlip struct {
	crtcID, fbID, flags, reserved uint32
	userData                      uint64
}

type fbDirty struct {
	fbID, flags, color, numClips uint32
	clips                        uint64
}

type clipRect struct{ x1, y1, x2, y2 uint16 }

type createDumb struct {
	height, width, bpp, flags uint32
	handle, pitch             uint32
	size                      uint64
}

type mapDumb struct {
	handle, pad_ uint32
	offset       uint64
}

type getCap struct{ capability, value uint64 }

// ioctl calls an ioctl, retrying when a signal interrupts it, as libdrm
// does.
func ioctl(fd int, req uintptr, arg unsafe.Pointer) error {
	for {
		_, _, e := syscall.Syscall(syscall.SYS_IOCTL, uintptr(fd), req, uintptr(arg))
		if e == syscall.EINTR || e == syscall.EAGAIN {
			continue
		}
		if e != 0 {
			return e
		}
		return nil
	}
}

func ptr[T any](s []T) uint64 {
	if len(s) == 0 {
		return 0
	}
	return uint64(uintptr(unsafe.Pointer(&s[0])))
}

// Device is an open DRM device (/dev/dri/cardN). The seat opens it and
// makes dtty its master; Device does not close it.
type Device struct {
	fd int
}

// NewDevice uses the DRM device open as fd.
func NewDevice(fd int) (*Device, error) {
	d := &Device{fd: fd}
	c := getCap{capability: capDumbBuffer}
	if err := ioctl(fd, ioctlGetCap, unsafe.Pointer(&c)); err != nil || c.value == 0 {
		return nil, errors.New("kms: the device has no dumb buffers")
	}
	return d, nil
}

// Fd is the device's file descriptor, to poll for page-flip events.
func (d *Device) Fd() int { return d.fd }

// Mode is a display mode of a connector.
type Mode struct {
	W, H      int
	Refresh   int // Hz
	Preferred bool
	info      modeInfo
}

func (m Mode) String() string { return fmt.Sprintf("%dx%d@%d", m.W, m.H, m.Refresh) }

// Connector is a display connector and what is attached to it.
type Connector struct {
	ID        uint32
	Name      string // as the kernel and other tools name it: HDMI-A-1, eDP-1
	Connected bool
	// MMWidth and MMHeight are the display's physical size, 0 when
	// unknown.
	MMWidth, MMHeight int
	Modes             []Mode
	// Encoder is the encoder in use, or 0; Encoders are those it can use.
	Encoder  uint32
	Encoders []uint32
}

// Encoder links connectors to CRTCs.
type Encoder struct {
	ID uint32
	// CRTC is the CRTC in use, or 0; PossibleCRTCs is a bit mask of
	// indexes into Resources.CRTCs.
	CRTC          uint32
	PossibleCRTCs uint32
}

// Resources are the device's CRTCs, connectors and encoders.
type Resources struct {
	CRTCs      []uint32
	Connectors []Connector
	Encoders   []Encoder
}

// connectorTypes are the kernel's names of connector types (DRM_MODE_
// CONNECTOR_*), by number.
var connectorTypes = []string{
	"Unknown", "VGA", "DVI-I", "DVI-D", "DVI-A", "Composite", "SVIDEO",
	"LVDS", "Component", "DIN", "DP", "HDMI-A", "HDMI-B", "TV", "eDP",
	"Virtual", "DSI", "DPI", "Writeback", "SPI", "USB",
}

func connectorName(typ, id uint32) string {
	name := "Unknown"
	if int(typ) < len(connectorTypes) {
		name = connectorTypes[typ]
	}
	return fmt.Sprintf("%s-%d", name, id)
}

// Resources reads the device's CRTCs, connectors and encoders.
func (d *Device) Resources() (*Resources, error) {
	var r cardRes
	var crtcs, conns, encs []uint32
	// The counts can grow between the two calls (hotplug): retry, as
	// libdrm does.
	for {
		r = cardRes{}
		if err := ioctl(d.fd, ioctlGetResources, unsafe.Pointer(&r)); err != nil {
			return nil, fmt.Errorf("kms: resources: %w", err)
		}
		nc, nn, ne := r.countCRTCs, r.countConnectors, r.countEncoders
		crtcs, conns, encs = make([]uint32, nc), make([]uint32, nn), make([]uint32, ne)
		r.crtcs, r.connectors, r.encoders, r.fbs, r.countFBs = ptr(crtcs), ptr(conns), ptr(encs), 0, 0
		err := ioctl(d.fd, ioctlGetResources, unsafe.Pointer(&r))
		runtime.KeepAlive(crtcs)
		runtime.KeepAlive(conns)
		runtime.KeepAlive(encs)
		if err != nil {
			return nil, fmt.Errorf("kms: resources: %w", err)
		}
		if r.countCRTCs <= nc && r.countConnectors <= nn && r.countEncoders <= ne {
			crtcs, conns, encs = crtcs[:r.countCRTCs], conns[:r.countConnectors], encs[:r.countEncoders]
			break
		}
	}
	res := &Resources{CRTCs: crtcs}
	for _, id := range conns {
		c, err := d.connector(id)
		if errors.Is(err, syscall.ENOENT) {
			continue // gone since: a display behind a dock was unplugged
		}
		if err != nil {
			return nil, err
		}
		res.Connectors = append(res.Connectors, c)
	}
	for _, id := range encs {
		e := getEncoder{encoderID: id}
		if err := ioctl(d.fd, ioctlGetEncoder, unsafe.Pointer(&e)); err != nil {
			return nil, fmt.Errorf("kms: encoder %d: %w", id, err)
		}
		res.Encoders = append(res.Encoders, Encoder{ID: id, CRTC: e.crtcID, PossibleCRTCs: e.possibleCRTCs})
	}
	return res, nil
}

func (d *Device) connector(id uint32) (Connector, error) {
	for {
		c := getConnector{connectorID: id}
		if err := ioctl(d.fd, ioctlGetConnector, unsafe.Pointer(&c)); err != nil {
			return Connector{}, fmt.Errorf("kms: connector %d: %w", id, err)
		}
		nm, ne := c.countModes, c.countEncoders
		modes, encs := make([]modeInfo, nm), make([]uint32, ne)
		c.modes, c.encoders, c.countProps, c.props, c.propValues = ptr(modes), ptr(encs), 0, 0, 0
		err := ioctl(d.fd, ioctlGetConnector, unsafe.Pointer(&c))
		runtime.KeepAlive(modes)
		runtime.KeepAlive(encs)
		if err != nil {
			return Connector{}, fmt.Errorf("kms: connector %d: %w", id, err)
		}
		if c.countModes > nm || c.countEncoders > ne {
			continue
		}
		conn := Connector{
			ID:        id,
			Name:      connectorName(c.connType, c.connTypeID),
			Connected: c.connection == connectorConnected,
			MMWidth:   int(c.mmWidth), MMHeight: int(c.mmHeight),
			Encoder:  c.encoderID,
			Encoders: encs[:c.countEncoders],
		}
		for _, m := range modes[:c.countModes] {
			conn.Modes = append(conn.Modes, Mode{
				W: int(m.HDisplay), H: int(m.VDisplay), Refresh: int(m.VRefresh),
				Preferred: m.Type&modeTypePreferred != 0, info: m,
			})
		}
		return conn, nil
	}
}

// Dumb is a dumb buffer: memory that KMS scans out and the CPU draws
// into, mapped into dtty, with a framebuffer for it.
type Dumb struct {
	W, H   int
	Stride int // in pixels
	FB     uint32
	Pix    []uint32
	handle uint32
	mem    []byte
}

// CreateDumb creates a w x h XRGB8888 dumb buffer, its framebuffer and
// its mapping.
func (d *Device) CreateDumb(w, h int) (*Dumb, error) {
	c := createDumb{width: uint32(w), height: uint32(h), bpp: 32}
	if err := ioctl(d.fd, ioctlCreateDumb, unsafe.Pointer(&c)); err != nil {
		return nil, fmt.Errorf("kms: create dumb buffer: %w", err)
	}
	b := &Dumb{W: w, H: h, Stride: int(c.pitch / 4), handle: c.handle}
	fb := fbCmd{width: uint32(w), height: uint32(h), pitch: c.pitch, bpp: 32, depth: 24, handle: c.handle}
	if err := ioctl(d.fd, ioctlAddFB, unsafe.Pointer(&fb)); err != nil {
		d.destroyHandle(c.handle)
		return nil, fmt.Errorf("kms: add framebuffer: %w", err)
	}
	b.FB = fb.fbID
	m := mapDumb{handle: c.handle}
	if err := ioctl(d.fd, ioctlMapDumb, unsafe.Pointer(&m)); err != nil {
		d.DestroyDumb(b)
		return nil, fmt.Errorf("kms: map dumb buffer: %w", err)
	}
	mem, err := syscall.Mmap(d.fd, int64(m.offset), int(c.size), syscall.PROT_READ|syscall.PROT_WRITE, syscall.MAP_SHARED)
	if err != nil {
		d.DestroyDumb(b)
		return nil, fmt.Errorf("kms: mmap dumb buffer: %w", err)
	}
	b.mem = mem
	b.Pix = unsafe.Slice((*uint32)(unsafe.Pointer(&mem[0])), len(mem)/4)
	return b, nil
}

// DestroyDumb frees a dumb buffer.
func (d *Device) DestroyDumb(b *Dumb) {
	if b.mem != nil {
		syscall.Munmap(b.mem)
		b.mem, b.Pix = nil, nil
	}
	if b.FB != 0 {
		fb := b.FB
		ioctl(d.fd, ioctlRmFB, unsafe.Pointer(&fb))
		b.FB = 0
	}
	d.destroyHandle(b.handle)
}

func (d *Device) destroyHandle(h uint32) {
	ioctl(d.fd, ioctlDestroyDumb, unsafe.Pointer(&h))
}

// CRTCState is what a CRTC shows, saved to be put back on exit.
type CRTCState struct {
	c modeCRTC
}

// GetCRTC reads the state of a CRTC.
func (d *Device) GetCRTC(id uint32) (CRTCState, error) {
	c := modeCRTC{crtcID: id}
	err := ioctl(d.fd, ioctlGetCRTC, unsafe.Pointer(&c))
	return CRTCState{c}, err
}

// RestoreCRTC shows again what a CRTC showed, on connector conn.
func (d *Device) RestoreCRTC(s CRTCState, conn uint32) error {
	if s.c.modeValid == 0 || s.c.fbID == 0 {
		return nil
	}
	c := s.c
	conns := []uint32{conn}
	c.setConnectors, c.countConnector = ptr(conns), 1
	err := ioctl(d.fd, ioctlSetCRTC, unsafe.Pointer(&c))
	runtime.KeepAlive(conns)
	return err
}

// SetCRTC shows framebuffer fb on connector conn through crtc, in mode
// m (a mode set).
func (d *Device) SetCRTC(crtc, fb, conn uint32, m Mode) error {
	conns := []uint32{conn}
	c := modeCRTC{
		setConnectors: ptr(conns), countConnector: 1,
		crtcID: crtc, fbID: fb, modeValid: 1, mode: m.info,
	}
	err := ioctl(d.fd, ioctlSetCRTC, unsafe.Pointer(&c))
	runtime.KeepAlive(conns)
	if err != nil {
		return fmt.Errorf("kms: set CRTC: %w", err)
	}
	d.hideCursor(crtc)
	return nil
}

// PageFlip shows fb on crtc at the next vertical blank. Events reports
// when it is done.
func (d *Device) PageFlip(crtc, fb uint32) error {
	// The event carries the CRTC back (user_data), so that a flip on
	// one display can be told from a flip on another.
	p := pageFlip{crtcID: crtc, fbID: fb, flags: pageFlipEvent, userData: uint64(crtc)}
	if err := ioctl(d.fd, ioctlPageFlip, unsafe.Pointer(&p)); err != nil {
		return fmt.Errorf("kms: page flip: %w", err)
	}
	return nil
}

// DirtyFB tells drivers that do not scan out from memory directly
// (virtio-gpu, udl) which parts of fb changed. Other drivers do not
// implement it, which is not an error.
func (d *Device) DirtyFB(fb uint32, rs []image.Rectangle) error {
	clips := make([]clipRect, 0, len(rs))
	for _, r := range rs {
		if r.Empty() {
			continue
		}
		clips = append(clips, clipRect{uint16(r.Min.X), uint16(r.Min.Y), uint16(r.Max.X), uint16(r.Max.Y)})
	}
	if len(clips) == 0 {
		return nil
	}
	c := fbDirty{fbID: fb, numClips: uint32(len(clips)), clips: ptr(clips)}
	err := ioctl(d.fd, ioctlDirtyFB, unsafe.Pointer(&c))
	runtime.KeepAlive(clips)
	if err == syscall.ENOSYS || err == syscall.EOPNOTSUPP {
		return nil
	}
	return err
}

// Events reads the device's pending events and returns the CRTCs whose
// page flips completed. The fd is read when poll says it is readable.
func (d *Device) Events() (flips []uint32, err error) {
	var buf [1024]byte
	n, err := syscall.Read(d.fd, buf[:])
	if err != nil {
		if err == syscall.EAGAIN || err == syscall.EINTR {
			return nil, nil
		}
		return nil, err
	}
	return parseEvents(buf[:n]), nil
}

// parseEvents returns the CRTCs of the page-flip events in what the DRM
// fd gave: a sequence of struct drm_event headers (type, length) and
// bodies. A flip event is struct drm_event_vblank, whose user_data
// (bytes 8 to 16) is the CRTC that PageFlip put there.
func parseEvents(b []byte) (flips []uint32) {
	for len(b) >= 8 {
		typ := *(*uint32)(unsafe.Pointer(&b[0]))
		n := int(*(*uint32)(unsafe.Pointer(&b[4])))
		if n < 8 || n > len(b) {
			break
		}
		if typ == eventFlipComplete && n >= 16 {
			flips = append(flips, uint32(*(*uint64)(unsafe.Pointer(&b[8]))))
		}
		b = b[n:]
	}
	return flips
}

// DPI returns the display's pixels per inch from its width in pixels and
// millimetres, or 96 when the size is unknown or not plausible
// (projectors and virtual displays often report 0 or a made-up size).
func DPI(px, mm int) float64 {
	if mm <= 0 {
		return 96
	}
	d := float64(px) / (float64(mm) / 25.4)
	if d < 50 || d > 600 {
		return 96
	}
	return d
}

// modeCursor is struct drm_mode_cursor.
type modeCursor struct {
	flags, crtcID uint32
	x, y          int32
	width, height uint32
	handle        uint32
}

// cursorBO is DRM_MODE_CURSOR_BO: set the cursor's image.
const cursorBO = 0x01

// hideCursor turns off the hardware cursor of a CRTC. A mode set leaves
// the cursor as it was, so the pointer of the compositor that had the
// display before (as on the VT dtty-kms was switched from) would stay
// on the screen, frozen, beside the one dtty-kms draws. A driver
// without a hardware cursor fails, and there is nothing to hide then.
func (d *Device) hideCursor(crtc uint32) {
	c := modeCursor{flags: cursorBO, crtcID: crtc}
	ioctl(d.fd, ioctlCursor, unsafe.Pointer(&c))
}
