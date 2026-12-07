// Copyright (c) 2026 Dinko Korunic <dinko.korunic@gmail.com>
//
// SPDX-FileCopyrightText: Copyright (c) 2026 Dinko Korunic <dinko.korunic@gmail.com>
// SPDX-License-Identifier: BSD-3-Clause

package betteralign

import (
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"golang.org/x/tools/go/analysis"
)

// TestUntrimmed pins declDir's mapping of -trimpath file names back to disk:
// without it GOFLAGS=-trimpath, common in CI, left export data naming
// go.uber.org/atomic@v1.11.0/int64.go, no directory, so the cross-package
// atomic pin silently missed its main target. A module-cache path is
// case-escaped (!foo), falls back to vendor/ without the version when the
// cache lacks it; the main module's path maps to its directory, found from
// the pass's own file when the driver leaves Module.Dir unset; a std file
// trims to its import path (os.file's internal/poll.FD).
func TestUntrimmed(t *testing.T) {
	tmp := t.TempDir()
	cache, root, bare := filepath.Join(tmp, "cache"), filepath.Join(tmp, "m"), filepath.Join(tmp, "bare")
	for _, d := range []string{
		filepath.Join(cache, "github.com", "!foo", "bar@v1.0.0", "x"),
		filepath.Join(root, "vendor"),
		filepath.Join(root, "p"),
		bare,
	} {
		if err := os.MkdirAll(d, 0o750); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module example.com/m\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	saved := gomodcache
	gomodcache = func() string { return cache }
	t.Cleanup(func() { gomodcache = saved })

	mainMod := &analysis.Module{Path: "example.com/m", Dir: root}
	self := filepath.Join(root, "p", "p.go")
	for _, tc := range []struct {
		fn   string
		mod  *analysis.Module
		self string
		want string
	}{
		{"github.com/Foo/bar@v1.0.0/x/a.go", nil, "", filepath.Join(cache, "github.com", "!foo", "bar@v1.0.0", "x", "a.go")},
		{"github.com/Foo/baz@v1.0.0/a.go", mainMod, "", filepath.Join(root, "vendor", "github.com", "Foo", "baz", "a.go")},
		{"github.com/Foo/baz@v1.0.0/a.go", nil, "", ""},
		{"example.com/m/sub/a.go", mainMod, "", filepath.Join(root, "sub", "a.go")},
		{"example.com/m/sub/a.go", &analysis.Module{Path: "example.com/m"}, self, filepath.Join(root, "sub", "a.go")},
		{"golang.org/x/net/http2/h.go", mainMod, "", filepath.Join(root, "vendor", "golang.org", "x", "net", "http2", "h.go")},
		{"golang.org/x/net/http2/h.go", &analysis.Module{Path: "example.com/b", Dir: bare}, "", ""},
		{"internal/poll/fd_mutex.go", nil, "", filepath.Join(goroot(), "src", "internal", "poll", "fd_mutex.go")},
		{"nosuchstd/x.go", mainMod, "", filepath.Join(root, "vendor", "nosuchstd", "x.go")},
	} {
		if got := untrimmed(tc.fn, tc.mod, tc.self); got != tc.want {
			t.Errorf("untrimmed(%q) = %q, want %q", tc.fn, got, tc.want)
		}
	}
}

// TestAtomicFieldsForms pins every syntactic route foreignAtomic's directory
// scan takes to a 64-bit atomic word: plain, renamed and dot imports, a
// pointer conversion, and the one hop through `p := &e`, `p = &e` and
// `var p = &e`. A blank import, a 32-bit call or a //go:build ignore file
// yields nothing.
func TestAtomicFieldsForms(t *testing.T) {
	dir := t.TempDir()
	for _, tc := range []struct{ name, src, want string }{
		{"plain", `import "sync/atomic"
func f(x *X) { atomic.AddInt64(&x.a, 1) }`, "a"},
		{"renamed", `import at "sync/atomic"
func f(x *X) { at.LoadUint64(&x.b[0].c) }`, "b c"},
		{"dot", `import . "sync/atomic"
func f(x *X) { AddInt64(&x.d, 1) }`, "d"},
		{"conversion", `import ("sync/atomic"; "unsafe")
func f(x *X) { atomic.AddInt64((*int64)(unsafe.Pointer(&x.e)), 1) }`, "e"},
		{"define hop", `import "sync/atomic"
func f(x *X) { p := &x.g; atomic.AddInt64(p, 1) }`, "g"},
		{"assign hop", `import "sync/atomic"
func f(x *X) { var p *int64; p = &x.h; atomic.AddInt64(p, 1) }`, "h"},
		{"var hop", `import "sync/atomic"
func f(x *X) { var a, b = g(); var p = &x.i; atomic.AddInt64(p, 1); _, _ = a, b }`, "i"},
		{"blank import", `import _ "sync/atomic"
func f(x *X) { AddInt64(&x.j, 1) }`, ""},
		{"32-bit", `import "sync/atomic"
func f(x *X) { atomic.AddInt32(&x.k, 1) }`, ""},
		{"never built", `//go:build ignore

import "sync/atomic"
func f(x *X) { atomic.AddInt64(&x.l, 1) }`, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := tc.src
			if strings.HasPrefix(src, "//go:build") {
				src = strings.Replace(src, "\n\n", "\n\npackage p\n\n", 1)
			} else {
				src = "package p\n\n" + src
			}
			path := filepath.Join(dir, strings.ReplaceAll(tc.name, " ", "_")+".go")
			if err := os.WriteFile(path, []byte(src), 0o600); err != nil {
				t.Fatal(err)
			}
			got := slices.Sorted(maps.Keys(atomicFields(path)))
			if s := strings.Join(got, " "); s != tc.want {
				t.Errorf("atomicFields = %q, want %q", s, tc.want)
			}
		})
	}
}

// TestScanExtTestForms pins how an external test package's positional
// literals of p's types are found under each import form: the default
// qualifier, a renamed one (through an elided pointer element), a dot import,
// and none for a blank import or a file that never imports p.
func TestScanExtTestForms(t *testing.T) {
	dir := t.TempDir()
	const pkgPath = "example.com/m/p"
	for _, tc := range []struct{ name, src, want string }{
		{"default", `import "example.com/m/p"
var _ = p.T{1, 2}
var _ = p.U{A: 1}`, "T"},
		{"renamed pointer", `import q "example.com/m/p"
var _ = []*q.T{{1, 2}}`, "T"},
		{"dot", `import . "example.com/m/p"
var _ = T{1, 2}`, "T"},
		{"blank", `import _ "example.com/m/p"
var _ = T{1, 2}`, ""},
		{"other import", `import "example.com/m/other"
var _ = other.T{1, 2}
const _ = "example.com/m/p"`, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(dir, strings.ReplaceAll(tc.name, " ", "_")+"_test.go")
			if err := os.WriteFile(path, []byte("package p_test\n\n"+tc.src+"\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			got := slices.Sorted(maps.Keys(scanExtTest(path, pkgPath, "p")))
			if s := strings.Join(got, " "); s != tc.want {
				t.Errorf("scanExtTest = %q, want %q", s, tc.want)
			}
		})
	}
}
