package vt

import ghostty "go.mitchellh.com/libghostty"

// LibraryVersion is the version of the libghostty-vt that is linked in,
// such as "1.0.2". It needs no terminal, so dtty -version can report it
// without opening a window.
func LibraryVersion() string { return ghostty.Version() }
