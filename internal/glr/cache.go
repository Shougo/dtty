package glr

/*
#include "glr.h"
*/
import "C"

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"os"
	"path/filepath"
	"unsafe"
)

// loadProgram sets up the program: from the binary that an earlier run
// saved in cacheDir for the same driver and shaders, or else compiled
// from source (and then saved). The cached binary skips the GLSL
// compiler, which is most of the program's cost in Mesa. It returns
// where the program came from, for the trace.
//
// The file is named after a hash of driver (vendor, renderer and
// version strings) and of the shader sources, so a driver update or a
// shader change makes a new file; a stale binary that the driver
// refuses anyway is compiled again and overwritten.
func loadProgram(cacheDir, driver string) (string, error) {
	path := ""
	if cacheDir != "" && C.glr_can_cache() {
		h := sha256.New()
		h.Write([]byte(driver))
		h.Write([]byte{0})
		h.Write([]byte(C.GoString(C.glr_vertex_source())))
		h.Write([]byte{0})
		h.Write([]byte(C.GoString(C.glr_fragment_source())))
		path = filepath.Join(cacheDir, "gl-program-"+hex.EncodeToString(h.Sum(nil)[:12]))
		if b, err := os.ReadFile(path); err == nil && len(b) > 4 {
			format := binary.LittleEndian.Uint32(b)
			if C.glr_program_load(C.uint32_t(format), unsafe.Pointer(&b[4]), C.int(len(b)-4)) {
				return "from cache", nil
			}
		}
	}
	if err := compile(); err != nil {
		return "", err
	}
	if path == "" {
		return "compiled", nil
	}
	if err := saveProgram(path); err != nil {
		return "compiled (not cached: " + err.Error() + ")", nil
	}
	return "compiled and cached", nil
}

// saveProgram writes the linked program's binary to path, through a
// temporary file so that another dtty starting meanwhile never reads
// half of it.
func saveProgram(path string) error {
	var format C.uint32_t
	buf := make([]byte, 64<<10)
	n := int(C.glr_program_binary(&format, unsafe.Pointer(&buf[0]), C.int(len(buf))))
	if n < 0 {
		buf = make([]byte, -n)
		n = int(C.glr_program_binary(&format, unsafe.Pointer(&buf[0]), C.int(len(buf))))
	}
	if n <= 0 {
		return os.ErrInvalid
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	out := make([]byte, 4+n)
	binary.LittleEndian.PutUint32(out, uint32(format))
	copy(out[4:], buf[:n])
	tmp, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".*")
	if err != nil {
		return err
	}
	if _, err := tmp.Write(out); err != nil {
		tmp.Close()
		os.Remove(tmp.Name())
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmp.Name())
		return err
	}
	return os.Rename(tmp.Name(), path)
}
