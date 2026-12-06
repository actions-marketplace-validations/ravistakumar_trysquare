// Package golang is trysquare's support for Go: finding packages, running
// their tests, measuring coverage and running mutants.
package golang

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"

	"github.com/ravistakumar/trysquare/internal/gotool"
)

// Package is one Go package in a snapshot.
type Package struct {
	ImportPath     string
	Name           string
	Dir            string // relative to the workspace root, "/"-separated; "." for the root
	ModuleDir      string // module root relative to the workspace root; "." for the root
	ModulePath     string
	GoFiles        []string
	CgoFiles       []string
	IgnoredGoFiles []string
	TestGoFiles    []string
	XTestGoFiles   []string
	Imports        []string
	TestImports    []string
	XTestImports   []string
	Error          string
}

// HasTests reports whether the package has any test files.
func (p *Package) HasTests() bool { return len(p.TestGoFiles)+len(p.XTestGoFiles) > 0 }

// Workspace is every package of every module under a root.
type Workspace struct {
	Root     string // absolute, symlinks resolved
	Modules  []string
	Packages []*Package
}

type listedPackage struct {
	ImportPath     string
	Name           string
	Dir            string
	Module         *struct{ Path, Dir string }
	GoFiles        []string
	CgoFiles       []string
	IgnoredGoFiles []string
	TestGoFiles    []string
	XTestGoFiles   []string
	Imports        []string
	TestImports    []string
	XTestImports   []string
	Error          *struct{ Err string }
}

const listFields = "-json=ImportPath,Name,Dir,Module,GoFiles,CgoFiles,IgnoredGoFiles,TestGoFiles,XTestGoFiles,Imports,TestImports,XTestImports,Error"

// Load lists the packages of every module under root. A root without any
// go.mod gives an empty workspace.
func Load(ctx context.Context, root string) (*Workspace, error) {
	resolved, err := filepath.EvalSymlinks(root)
	if err != nil {
		return nil, err
	}
	ws := &Workspace{Root: resolved}
	ws.Modules, err = findModules(resolved)
	if err != nil {
		return nil, err
	}
	for _, mod := range ws.Modules {
		out, err := gotool.Runner{Dir: filepath.Join(resolved, filepath.FromSlash(mod))}.Output(ctx, "list", "-e", listFields, "./...")
		if err != nil && len(out) == 0 {
			return nil, err
		}
		dec := json.NewDecoder(strings.NewReader(string(out)))
		for {
			var lp listedPackage
			if err := dec.Decode(&lp); err != nil {
				if errors.Is(err, io.EOF) {
					break
				}
				return nil, err
			}
			ws.Packages = append(ws.Packages, ws.convert(lp, mod))
		}
	}
	sort.Slice(ws.Packages, func(i, j int) bool { return ws.Packages[i].ImportPath < ws.Packages[j].ImportPath })
	return ws, nil
}

func (ws *Workspace) convert(lp listedPackage, mod string) *Package {
	dir := lp.Dir
	if rel, err := filepath.Rel(ws.Root, dir); err == nil {
		dir = filepath.ToSlash(rel)
	}
	p := &Package{
		ImportPath: lp.ImportPath, Name: lp.Name, Dir: dir, ModuleDir: mod,
		GoFiles: lp.GoFiles, CgoFiles: lp.CgoFiles, IgnoredGoFiles: lp.IgnoredGoFiles,
		TestGoFiles: lp.TestGoFiles, XTestGoFiles: lp.XTestGoFiles,
		Imports: lp.Imports, TestImports: lp.TestImports, XTestImports: lp.XTestImports,
	}
	if lp.Module != nil {
		p.ModulePath = lp.Module.Path
	}
	if lp.Error != nil {
		p.Error = lp.Error.Err
	}
	return p
}

// findModules returns the directories under root holding a go.mod, relative
// to root, skipping vendor, testdata and hidden or underscore directories.
func findModules(root string) ([]string, error) {
	var mods []string
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil // unreadable directories are skipped
		}
		if d.IsDir() {
			name := d.Name()
			if p != root && (name == "vendor" || name == "testdata" || name == "node_modules" || strings.HasPrefix(name, ".") || strings.HasPrefix(name, "_")) {
				return filepath.SkipDir
			}
			return nil
		}
		if d.Name() == "go.mod" {
			rel, _ := filepath.Rel(root, filepath.Dir(p))
			mods = append(mods, filepath.ToSlash(rel))
		}
		return nil
	})
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	sort.Strings(mods)
	return mods, nil
}

// PackageOf returns the package in the directory of relFile, or nil.
func (ws *Workspace) PackageOf(relFile string) *Package {
	return ws.packageInDir(path.Dir(relFile))
}

func (ws *Workspace) packageInDir(dir string) *Package {
	for _, p := range ws.Packages {
		if p.Dir == dir {
			return p
		}
	}
	return nil
}

// Package returns the package with the given import path, or nil.
func (ws *Workspace) Package(importPath string) *Package {
	for _, p := range ws.Packages {
		if p.ImportPath == importPath {
			return p
		}
	}
	return nil
}

// owners returns the packages a changed file belongs to: the package in its
// directory, the package whose testdata holds it, or every package of a
// module whose go.mod or go.sum changed.
func (ws *Workspace) owners(file string) []*Package {
	base := path.Base(file)
	if base == "go.mod" || base == "go.sum" {
		mod := path.Dir(file)
		var out []*Package
		for _, p := range ws.Packages {
			if p.ModuleDir == mod {
				out = append(out, p)
			}
		}
		return out
	}
	if i := strings.Index("/"+file, "/testdata/"); i >= 0 {
		dir := strings.TrimSuffix(("/" + file)[:i], "/")
		dir = strings.TrimPrefix(dir, "/")
		if dir == "" {
			dir = "."
		}
		if p := ws.packageInDir(dir); p != nil {
			return []*Package{p}
		}
		return nil
	}
	if p := ws.PackageOf(file); p != nil {
		return []*Package{p}
	}
	return nil
}

// Impacted returns the packages whose tests could be affected by the changed
// files: their owners, every package that imports those (transitively), and
// packages whose tests import any of them. Sorted by import path.
func (ws *Workspace) Impacted(changed []string) []*Package {
	importers := make(map[string][]string)     // imported -> importing packages
	testImporters := make(map[string][]string) // imported -> packages whose tests import it
	for _, p := range ws.Packages {
		for _, imp := range p.Imports {
			importers[imp] = append(importers[imp], p.ImportPath)
		}
		for _, imp := range append(append([]string(nil), p.TestImports...), p.XTestImports...) {
			testImporters[imp] = append(testImporters[imp], p.ImportPath)
		}
	}
	set := make(map[string]bool)
	var queue []string
	for _, f := range changed {
		for _, p := range ws.owners(f) {
			if !set[p.ImportPath] {
				set[p.ImportPath] = true
				queue = append(queue, p.ImportPath)
			}
		}
	}
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		for _, imp := range importers[cur] {
			if !set[imp] {
				set[imp] = true
				queue = append(queue, imp)
			}
		}
		for _, imp := range testImporters[cur] {
			set[imp] = true // a test importer is affected, but nothing imports a test
		}
	}
	var out []*Package
	for _, p := range ws.Packages {
		if set[p.ImportPath] {
			out = append(out, p)
		}
	}
	return out
}
