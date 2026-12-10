//go:build !dynamic

package vt

// The same flags as go-libghostty's, for the C helpers in rows.go.

// #cgo pkg-config: --static libghostty-vt-static
// #cgo CFLAGS: -DGHOSTTY_STATIC
import "C"
