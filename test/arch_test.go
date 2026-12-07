package test

import (
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strings"
	"testing"
)

// TestArchitectureBoundaries enforces that CLI and GUI shells only depend on core/service and core/errors,
// and that desktop GUI code never imports os/exec.
func TestArchitectureBoundaries(t *testing.T) {
	allowedCorePkgs := map[string]bool{
		"github.com/git-slate/git-slate/core/service": true,
		"github.com/git-slate/git-slate/core/errors":  true,
		"github.com/git-slate/git-slate/core/i18n":    true,
	}

	checkDir := func(relDir string, forbidExec bool) {
		root := filepath.Join("..", relDir)
		_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(p, ".go") || strings.HasSuffix(p, "_test.go") {
				return nil
			}
			fset := token.NewFileSet()
			f, err := parser.ParseFile(fset, p, nil, parser.ImportsOnly)
			if err != nil {
				t.Errorf("parse %s: %v", p, err)
				return nil
			}
			for _, imp := range f.Imports {
				pkg := strings.Trim(imp.Path.Value, `"`)
				if strings.HasPrefix(pkg, "github.com/git-slate/git-slate/core/") && !allowedCorePkgs[pkg] {
					t.Errorf("architecture violation: %s imports internal core package %s (must go through core/service)", p, pkg)
				}
				if forbidExec && pkg == "os/exec" {
					t.Errorf("architecture violation: %s imports os/exec (GUI must not exec git or CLI)", p)
				}
			}
			return nil
		})
	}

	checkDir("cmd/git-slate", false)
	checkDir("cmd/desktop", true)
}
