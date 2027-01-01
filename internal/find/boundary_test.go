package find_test

import (
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// TestHostOSIsolationBoundary enforces AGENTS.md Section 2.1: core userland and
// wire packages must never import host OS VFS, filepath, syscall, or TTY packages.
func TestHostOSIsolationBoundary(t *testing.T) {
	coreDirs := []string{
		"../datum",
		"../z9err",
		"../z9uri",
		"../z9wire",
		"../z9stream",
		"../z9ro",
		"../find",
		"../z9fmt",
	}
	forbidden := map[string]bool{
		"os":                   true,
		"os/exec":              true,
		"os/signal":            true,
		"os/user":              true,
		"io/fs":                true,
		"path/filepath":        true,
		"syscall":              true,
		"net":                  true,
		"net/url":              true,
		"golang.org/x/sys/unix": true,
		"golang.org/x/term":    true,
	}

	fset := token.NewFileSet()
	for _, dir := range coreDirs {
		entries, err := os.ReadDir(dir)
		if err != nil {
			t.Fatalf("ReadDir(%s): %v", dir, err)
		}
		for _, e := range entries {
			name := e.Name()
			if e.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
				continue
			}
			fullPath := filepath.Join(dir, name)
			f, err := parser.ParseFile(fset, fullPath, nil, parser.ImportsOnly)
			if err != nil {
				t.Fatalf("ParseFile(%s): %v", fullPath, err)
			}
			for _, imp := range f.Imports {
				pkgPath, err := strconv.Unquote(imp.Path.Value)
				if err != nil {
					t.Fatalf("Unquote(%s): %v", imp.Path.Value, err)
				}
				if forbidden[pkgPath] {
					t.Errorf("host-isolation violation: %s imports forbidden package %q", fullPath, pkgPath)
				}
			}
		}
	}
}
