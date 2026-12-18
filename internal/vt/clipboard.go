package vt

import (
	"strings"

	ghostty "go.mitchellh.com/libghostty"
)

// maxClipboardWrite bounds the text a program may put in the clipboard
// with one OSC 52 write.
const maxClipboardWrite = 8 << 20

// clipWrite is a clipboard write a program asked for, waiting for the
// front end (TakeClipboardWrite).
type clipWrite struct {
	text    string
	primary bool
}

// clipboardWrite takes a program's clipboard write (OSC 52, and the
// Kitty clipboard protocol): only text, kept for TakeClipboardWrite.
// Reads are not supported: no read effect is installed, so a program
// cannot learn what the clipboard holds.
func (vt *Terminal) clipboardWrite(_ *ghostty.Terminal, w ghostty.ClipboardWrite) ghostty.ClipboardWriteReply {
	text, ok := "", false
	for _, c := range w.Contents {
		if mime := strings.ToLower(c.MIME); mime == "text/plain" || strings.HasPrefix(mime, "text/plain;") {
			text, ok = string(c.Data), true
			break
		}
	}
	if !ok {
		return ghostty.ClipboardWriteReply{Result: ghostty.ClipboardWriteUnsupported}
	}
	if len(text) > maxClipboardWrite {
		return ghostty.ClipboardWriteReply{Result: ghostty.ClipboardWriteDenied}
	}
	vt.clip = &clipWrite{text: text, primary: w.Location != ghostty.ClipboardLocationStandard}
	return ghostty.ClipboardWriteReply{Result: ghostty.ClipboardWriteSuccess}
}

// TakeClipboardWrite returns the last clipboard write a program asked
// for since the last call: the text and whether it is for the primary
// selection rather than the clipboard.
func (vt *Terminal) TakeClipboardWrite() (text string, primary, ok bool) {
	if vt.clip == nil {
		return "", false, false
	}
	c := vt.clip
	vt.clip = nil
	return c.text, c.primary, true
}
