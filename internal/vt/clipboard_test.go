package vt

import (
	"bytes"
	"encoding/base64"
	"testing"
)

func TestClipboardWrite(t *testing.T) {
	vt := newTerm(t, nil)
	b64 := base64.StdEncoding.EncodeToString([]byte("copied 漢字"))
	vt.Write([]byte("\x1b]52;c;" + b64 + "\x07"))
	text, primary, ok := vt.TakeClipboardWrite()
	if !ok || text != "copied 漢字" || primary {
		t.Errorf("clipboard: %q primary %v ok %v", text, primary, ok)
	}
	if _, _, ok := vt.TakeClipboardWrite(); ok {
		t.Error("taken twice")
	}
	vt.Write([]byte("\x1b]52;p;" + base64.StdEncoding.EncodeToString([]byte("sel")) + "\x1b\\"))
	if text, primary, ok := vt.TakeClipboardWrite(); !ok || text != "sel" || !primary {
		t.Errorf("primary: %q primary %v ok %v", text, primary, ok)
	}
}

// TestClipboardReadRefused: a program asking for the clipboard gets no
// answer.
func TestClipboardReadRefused(t *testing.T) {
	var out bytes.Buffer
	vt := newTerm(t, &out)
	vt.Write([]byte("\x1b]52;c;?\x07"))
	if out.Len() != 0 {
		t.Errorf("answered a clipboard read: %q", out.String())
	}
	if _, _, ok := vt.TakeClipboardWrite(); ok {
		t.Error("a read was taken as a write")
	}
}
