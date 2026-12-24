package main

import (
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestArchitectureLayering(t *testing.T) {
	root := filepath.Join("..", "..")
	allowed := map[string]map[string]bool{
		"internal/textwidth": {},
		"internal/sys":       {},
		"internal/net":       {},
		"internal/table":     {"github.com/corrupt952/tbdsh/internal/textwidth": true},
		"internal/repl":      {"github.com/corrupt952/tbdsh/internal/textwidth": true},
		"internal/syntax":    {"github.com/corrupt952/tbdsh/internal/table": true},
		"internal/formats": {
			"github.com/corrupt952/tbdsh/internal/table":     true,
			"github.com/corrupt952/tbdsh/internal/textwidth": true,
		},
		"internal/engine": {
			"github.com/corrupt952/tbdsh/internal/table":   true,
			"github.com/corrupt952/tbdsh/internal/syntax":  true,
			"github.com/corrupt952/tbdsh/internal/formats": true,
			"github.com/corrupt952/tbdsh/internal/sys":     true,
			"github.com/corrupt952/tbdsh/internal/net":     true,
			"github.com/corrupt952/tbdsh/internal/repl":    true,
		},
		"cmd/tbdsh": {
			"github.com/corrupt952/tbdsh/internal/table":   true,
			"github.com/corrupt952/tbdsh/internal/syntax":  true,
			"github.com/corrupt952/tbdsh/internal/formats": true,
			"github.com/corrupt952/tbdsh/internal/sys":     true,
			"github.com/corrupt952/tbdsh/internal/net":     true,
			"github.com/corrupt952/tbdsh/internal/repl":    true,
			"github.com/corrupt952/tbdsh/internal/engine":  true,
		},
	}

	fset := token.NewFileSet()
	for pkgDir, allowSet := range allowed {
		absDir := filepath.Join(root, pkgDir)
		entries, err := os.ReadDir(absDir)
		if err != nil {
			t.Fatalf("ReadDir(%s): %v", pkgDir, err)
		}
		for _, ent := range entries {
			if ent.IsDir() || !strings.HasSuffix(ent.Name(), ".go") {
				continue
			}
			fpath := filepath.Join(absDir, ent.Name())
			f, err := parser.ParseFile(fset, fpath, nil, parser.ImportsOnly)
			if err != nil {
				t.Fatalf("ParseFile(%s): %v", fpath, err)
			}
			for _, imp := range f.Imports {
				impPath := strings.Trim(imp.Path.Value, `"`)
				if !strings.HasPrefix(impPath, "github.com/corrupt952/tbdsh/") {
					continue
				}
				if !allowSet[impPath] {
					t.Errorf("layering violation: %s (%s) imports forbidden internal package %q", pkgDir, ent.Name(), impPath)
				}
			}
		}
	}
}
