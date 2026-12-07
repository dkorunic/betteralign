//go:build amd64 || arm64

package classic

// The go.mod's go 1.25 predates the Green Tea GC, so the pointer-bytes
// diagnostic keeps its classic "bytes saved" wording (see greenTeaGC). A
// module is needed: a GOPATH-mode fixture reads as the toolchain's version.
type PointerBad struct { // want `^8000 bytes saved: struct with 8008 pointer bytes could be 8$`
	buf [1000]uintptr
	P   *int
}
