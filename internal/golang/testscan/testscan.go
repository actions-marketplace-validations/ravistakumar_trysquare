// Package testscan inventories Go test functions so that a change which
// removes, weakens, skips or rewrites a pre-existing test can be reported.
package testscan

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"go/ast"
	"go/parser"
	"go/printer"
	"go/token"
	"path"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/ravistakumar/trysquare/internal/evidence"
)

// TestFunc is one test, fuzz test, example or benchmark.
type TestFunc struct {
	Path       string
	Name       string
	Kind       string // test, fuzz, example, benchmark, or helper (a same-file function taking a testing value)
	Line       int
	BodyHash   string
	Assertions int
	Skips      bool
}

var testKinds = []struct{ prefix, kind string }{
	{"Test", "test"}, {"Fuzz", "fuzz"}, {"Example", "example"}, {"Benchmark", "benchmark"},
}

// kindOf applies the go test naming rule: the prefix, then nothing or a
// rune that is not a lower-case letter.
func kindOf(name string) string {
	for _, k := range testKinds {
		if !strings.HasPrefix(name, k.prefix) {
			continue
		}
		rest := name[len(k.prefix):]
		if rest == "" {
			return k.kind
		}
		r, _ := utf8.DecodeRuneInString(rest)
		if !unicode.IsLower(r) {
			return k.kind
		}
	}
	return ""
}

var (
	assertMethods = map[string]bool{"Error": true, "Errorf": true, "Fatal": true, "Fatalf": true, "Fail": true, "FailNow": true}
	skipMethods   = map[string]bool{"Skip": true, "Skipf": true, "SkipNow": true}
)

// testingParam reports whether a type is *testing.T, *testing.F,
// *testing.B or testing.TB.
func testingParam(t ast.Expr) bool {
	if s, ok := t.(*ast.StarExpr); ok {
		t = s.X
	}
	sel, ok := t.(*ast.SelectorExpr)
	if !ok {
		return false
	}
	pkg, ok := sel.X.(*ast.Ident)
	if !ok || pkg.Name != "testing" {
		return false
	}
	switch sel.Sel.Name {
	case "T", "F", "B", "TB":
		return true
	}
	return false
}

// testingNames returns the names of fn's testing parameters.
func testingNames(ft *ast.FuncType) map[string]bool {
	names := map[string]bool{}
	if ft.Params == nil {
		return names
	}
	for _, f := range ft.Params.List {
		if testingParam(f.Type) {
			for _, n := range f.Names {
				names[n.Name] = true
			}
		}
	}
	return names
}

// scan counts assertions and skips in body: calls on the testing values
// (including those of subtest closures) and assert/require calls. It also
// counts calls to each same-file helper.
func scan(body *ast.BlockStmt, names map[string]bool) (assertions int, skips bool, calls map[string]int) {
	calls = map[string]int{}
	ast.Inspect(body, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.FuncLit:
			for k := range testingNames(n.Type) {
				names[k] = true
			}
		case *ast.CallExpr:
			switch fun := n.Fun.(type) {
			case *ast.Ident:
				calls[fun.Name]++
			case *ast.SelectorExpr:
				x, ok := fun.X.(*ast.Ident)
				if !ok {
					break
				}
				switch {
				case x.Name == "assert" || x.Name == "require":
					assertions++
				case names[x.Name] && assertMethods[fun.Sel.Name]:
					assertions++
				case names[x.Name] && skipMethods[fun.Sel.Name]:
					skips = true
				}
			}
		}
		return true
	})
	return assertions, skips, calls
}

// bodyHash hashes the printed body, which carries no comments (the file is
// parsed without them), with blank lines and indentation removed, so
// comment-only and layout-only edits leave it unchanged.
func bodyHash(fset *token.FileSet, body *ast.BlockStmt) string {
	var buf bytes.Buffer
	_ = printer.Fprint(&buf, fset, body)
	var norm strings.Builder
	for _, l := range strings.Split(buf.String(), "\n") {
		if l = strings.TrimSpace(l); l != "" {
			norm.WriteString(l)
			norm.WriteByte('\n')
		}
	}
	sum := sha256.Sum256([]byte(norm.String()))
	return hex.EncodeToString(sum[:])
}

// Inventory lists the test functions of one _test.go file.
func Inventory(path string, src []byte) ([]TestFunc, error) {
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, path, src, parser.SkipObjectResolution)
	if err != nil {
		return nil, err
	}
	type helper struct {
		fn         *ast.FuncDecl
		assertions int
		skips      bool
	}
	helpers := map[string]helper{}
	var tests []*ast.FuncDecl
	for _, d := range f.Decls {
		fn, ok := d.(*ast.FuncDecl)
		if !ok || fn.Body == nil || fn.Recv != nil {
			continue
		}
		if kindOf(fn.Name.Name) != "" {
			tests = append(tests, fn)
			continue
		}
		if names := testingNames(fn.Type); len(names) > 0 {
			a, skips, _ := scan(fn.Body, names)
			helpers[fn.Name.Name] = helper{fn, a, skips}
		}
	}
	var out []TestFunc
	for _, fn := range tests {
		names := testingNames(fn.Type)
		a, skips, calls := scan(fn.Body, names)
		for name, n := range calls {
			if h, ok := helpers[name]; ok {
				a += h.assertions * n // one level: helpers of helpers are not followed
				skips = skips || h.skips
			}
		}
		out = append(out, TestFunc{
			Path: path, Name: fn.Name.Name, Kind: kindOf(fn.Name.Name),
			Line:     fset.PositionFor(fn.Pos(), false).Line,
			BodyHash: bodyHash(fset, fn.Body), Assertions: a, Skips: skips,
		})
	}
	// Helpers are inventoried too, so a helper rewritten or weakened under
	// unchanged tests is still reported.
	for _, name := range sortedNames(helpers) {
		h := helpers[name]
		out = append(out, TestFunc{
			Path: path, Name: name, Kind: "helper",
			Line:     fset.PositionFor(h.fn.Pos(), false).Line,
			BodyHash: bodyHash(fset, h.fn.Body), Assertions: h.assertions, Skips: h.skips,
		})
	}
	return out, nil
}

func sortedNames[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func isTestdata(p string) bool { return strings.Contains("/"+p, "/testdata/") }

// Compare reports how pre-existing tests changed from base to head. Tests
// are matched by directory and name, so a test moved between files of one
// package is not an edit. New tests are not edits.
func Compare(base, head []TestFunc, testdataChanged []evidence.FileChange) []evidence.TestEdit {
	key := func(t TestFunc) string { return path.Dir(t.Path) + "\x00" + t.Name }
	heads := map[string]TestFunc{}
	for _, t := range head {
		heads[key(t)] = t
	}
	out := []evidence.TestEdit{}
	for _, b := range base {
		h, ok := heads[key(b)]
		if !ok {
			out = append(out, evidence.TestEdit{Path: b.Path, Test: b.Name, Kind: evidence.EditRemoved, Line: b.Line, AssertionsBefore: b.Assertions})
			continue
		}
		// Assertions are compared even when the body is unchanged: a test
		// weakens when a helper it calls stops asserting.
		switch {
		case h.Assertions < b.Assertions:
			out = append(out, evidence.TestEdit{Path: h.Path, Test: h.Name, Kind: evidence.EditAssertionsReduced, Line: h.Line, AssertionsBefore: b.Assertions, AssertionsAfter: h.Assertions})
		case h.BodyHash != b.BodyHash:
			out = append(out, evidence.TestEdit{Path: h.Path, Test: h.Name, Kind: evidence.EditBodyChanged, Line: h.Line, AssertionsBefore: b.Assertions, AssertionsAfter: h.Assertions})
		}
		if !b.Skips && h.Skips {
			out = append(out, evidence.TestEdit{Path: h.Path, Test: h.Name, Kind: evidence.EditSkipAdded, Line: h.Line, AssertionsBefore: b.Assertions, AssertionsAfter: h.Assertions})
		}
	}
	for _, f := range testdataChanged {
		switch {
		case f.Status == evidence.StatusModified || f.Status == evidence.StatusDeleted:
			if isTestdata(f.Path) {
				out = append(out, evidence.TestEdit{Path: f.Path, Kind: evidence.EditTestdataChanged})
			}
		case f.Status == evidence.StatusRenamed && isTestdata(f.OldPath):
			out = append(out, evidence.TestEdit{Path: f.OldPath, Kind: evidence.EditTestdataChanged})
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Path != out[j].Path {
			return out[i].Path < out[j].Path
		}
		if out[i].Test != out[j].Test {
			return out[i].Test < out[j].Test
		}
		return out[i].Kind < out[j].Kind
	})
	return out
}
