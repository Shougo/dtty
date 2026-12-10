//go:build dynamic

package vt

// The same flags as go-libghostty's, for the C helpers in rows.go.

// #cgo pkg-config: libghostty-vt
import "C"
