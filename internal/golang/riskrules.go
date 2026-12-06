package golang

import (
	"bytes"
	"go/ast"
	"go/parser"
	"go/printer"
	"go/token"
	"sort"
	"strconv"
	"strings"

	"github.com/ravistakumar/trysquare/internal/evidence"
)

var (
	dangerousImports = map[string]bool{"unsafe": true, "os/exec": true, "syscall": true, "plugin": true}
	sensitiveImports = map[string]bool{"net": true, "net/http": true, "database/sql": true}
)

const (
	reasonConcurrency = "concurrency change: races and deadlocks rarely show in tests"
	reasonErrCheck    = "an error check was removed"
	reasonExit        = "can stop the process"
	reasonDelete      = "deletes files"
)

// goFile is a parsed source file; a nil or unparsable source is empty.
type goFile struct {
	fset *token.FileSet
	f    *ast.File
}

func parseGo(path string, src []byte) *goFile {
	if src == nil {
		return nil
	}
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, path, src, parser.SkipObjectResolution)
	if err != nil {
		return nil
	}
	return &goFile{fset, f}
}

func (g *goFile) line(p token.Pos) int { return g.fset.PositionFor(p, false).Line }

// AssessGo finds risky changes in one non-test Go file from its syntax.
// base is nil for an added file and head is nil for a deleted one.
func AssessGo(path string, base, head []byte, changed []evidence.LineRange) []evidence.Finding {
	b, h := parseGo(path, base), parseGo(path, head)
	if head != nil && h == nil {
		return nil // head does not parse; the build will say so
	}
	if h != nil && ast.IsGenerated(h.f) {
		return nil
	}
	var out []evidence.Finding
	add := func(kind string, level evidence.Level, reason string, lines []int) {
		out = append(out, evidence.Finding{Kind: kind, Level: level, Path: path, Reason: reason, Lines: evidence.Ranges(dedupe(lines))})
	}

	if h != nil {
		lineRules(h, changed, add)
		for _, imp := range newImports(b, h) {
			switch {
			case dangerousImports[imp.path]:
				add("dangerous-import", evidence.LevelHigh, "new use of "+imp.path, []int{imp.line})
			case sensitiveImports[imp.path] || imp.path == "crypto" || strings.HasPrefix(imp.path, "crypto/"):
				add("sensitive-import", evidence.LevelMedium, "new use of "+imp.path, []int{imp.line})
			}
		}
	}
	if b != nil {
		baseChecks, headChecks := errChecks(b), errChecks(h)
		for _, name := range sortedKeys(baseChecks) {
			if hc, ok := headChecks[name]; ok && hc.n < baseChecks[name].n {
				add("error-check-removed", evidence.LevelHigh, reasonErrCheck, []int{hc.line})
			}
		}
		baseAPI, headAPI := Exports(b), Exports(h)
		for _, name := range sortedKeys(baseAPI) {
			hs, ok := headAPI[name]
			switch {
			case !ok:
				add("exported-api-removed", evidence.LevelHigh, "exported API removed: callers may break ("+name+")", nil)
			case baseAPI[name].sig != "" && hs.sig != baseAPI[name].sig:
				add("exported-api-changed", evidence.LevelMedium, "exported API changed ("+name+")", []int{hs.line})
			}
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Kind != out[j].Kind {
			return out[i].Kind < out[j].Kind
		}
		return out[i].Reason < out[j].Reason
	})
	return out
}

func dedupe(lines []int) []int {
	sort.Ints(lines)
	var out []int
	for i, l := range lines {
		if i == 0 || l != lines[i-1] {
			out = append(out, l)
		}
	}
	return out
}

func sortedKeys[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// lineRules flags concurrency, process exits and file deletion on changed
// lines, one finding per kind.
func lineRules(h *goFile, changed []evidence.LineRange, add func(string, evidence.Level, string, []int)) {
	on := map[int]bool{}
	for _, l := range evidence.Lines(changed) {
		on[l] = true
	}
	var conc, exit, del []int
	ast.Inspect(h.f, func(n ast.Node) bool {
		if n == nil {
			return true
		}
		l := h.line(n.Pos())
		if !on[l] {
			return true
		}
		switch n := n.(type) {
		case *ast.GoStmt, *ast.SendStmt, *ast.SelectStmt:
			conc = append(conc, l)
		case *ast.UnaryExpr:
			if n.Op == token.ARROW {
				conc = append(conc, l)
			}
		case *ast.SelectorExpr:
			if x, ok := n.X.(*ast.Ident); ok && (x.Name == "sync" || x.Name == "atomic") {
				conc = append(conc, l)
			}
		case *ast.CallExpr:
			switch fun := n.Fun.(type) {
			case *ast.Ident:
				if fun.Name == "panic" {
					exit = append(exit, l)
				}
			case *ast.SelectorExpr:
				x, ok := fun.X.(*ast.Ident)
				if !ok {
					break
				}
				switch {
				case x.Name == "os" && fun.Sel.Name == "Exit",
					x.Name == "log" && strings.HasPrefix(fun.Sel.Name, "Fatal"):
					exit = append(exit, l)
				case x.Name == "os" && (fun.Sel.Name == "Remove" || fun.Sel.Name == "RemoveAll"):
					del = append(del, l)
				}
			}
		}
		return true
	})
	if len(conc) > 0 {
		add("concurrency", evidence.LevelMedium, reasonConcurrency, conc)
	}
	if len(exit) > 0 {
		add("process-exit", evidence.LevelMedium, reasonExit, exit)
	}
	if len(del) > 0 {
		add("file-deletion", evidence.LevelMedium, reasonDelete, del)
	}
}

type importAt struct {
	path string
	line int
}

func newImports(b, h *goFile) []importAt {
	had := map[string]bool{}
	if b != nil {
		for _, imp := range b.f.Imports {
			p, _ := strconv.Unquote(imp.Path.Value)
			had[p] = true
		}
	}
	var out []importAt
	for _, imp := range h.f.Imports {
		p, _ := strconv.Unquote(imp.Path.Value)
		if !had[p] {
			out = append(out, importAt{p, h.line(imp.Pos())})
		}
	}
	return out
}

type count struct{ n, line int }

func funcKey(d *ast.FuncDecl) string {
	name := funcNameOf(d)
	return name
}

// funcNameOf is "Name" or "Recv.Name".
func funcNameOf(d *ast.FuncDecl) string {
	if d.Recv == nil || len(d.Recv.List) == 0 {
		return d.Name.Name
	}
	t := d.Recv.List[0].Type
	for {
		switch x := t.(type) {
		case *ast.StarExpr:
			t = x.X
			continue
		case *ast.IndexExpr:
			t = x.X
			continue
		case *ast.IndexListExpr:
			t = x.X
			continue
		case *ast.ParenExpr:
			t = x.X
			continue
		case *ast.Ident:
			return x.Name + "." + d.Name.Name
		}
		return d.Name.Name
	}
}

func isNil(e ast.Expr) bool {
	id, ok := e.(*ast.Ident)
	return ok && id.Name == "nil"
}

func isErr(e ast.Expr) bool {
	id, ok := e.(*ast.Ident)
	return ok && id.Name == "err"
}

// errChecks counts `err != nil` comparisons per function.
func errChecks(g *goFile) map[string]count {
	out := map[string]count{}
	if g == nil {
		return out
	}
	for _, d := range g.f.Decls {
		fn, ok := d.(*ast.FuncDecl)
		if !ok || fn.Body == nil {
			continue
		}
		c := count{line: g.line(fn.Pos())}
		ast.Inspect(fn.Body, func(n ast.Node) bool {
			if be, ok := n.(*ast.BinaryExpr); ok && be.Op == token.NEQ &&
				((isErr(be.X) && isNil(be.Y)) || (isNil(be.X) && isErr(be.Y))) {
				c.n++
			}
			return true
		})
		out[funcKey(fn)] = c
	}
	return out
}

// Export is an exported top-level name of a file.
type Export struct {
	sig  string // for funcs and methods: the printed signature
	line int
}

// Exports lists a file's exported funcs, methods ("Recv.Name"), types and
// vars. A nil file has none.
func Exports(g *goFile) map[string]Export {
	out := map[string]Export{}
	if g == nil {
		return out
	}
	for _, d := range g.f.Decls {
		switch d := d.(type) {
		case *ast.FuncDecl:
			if !d.Name.IsExported() {
				continue
			}
			var buf bytes.Buffer
			ft := *d.Type
			_ = printer.Fprint(&buf, g.fset, &ft)
			sig := strings.Join(strings.Fields(buf.String()), " ")
			if d.Recv != nil && len(d.Recv.List) > 0 {
				var rb bytes.Buffer
				_ = printer.Fprint(&rb, g.fset, d.Recv.List[0].Type)
				sig = "(" + rb.String() + ") " + sig
			}
			out[funcNameOf(d)] = Export{sig: sig, line: g.line(d.Pos())}
		case *ast.GenDecl:
			if d.Tok != token.TYPE && d.Tok != token.VAR {
				continue
			}
			for _, s := range d.Specs {
				switch s := s.(type) {
				case *ast.TypeSpec:
					if s.Name.IsExported() {
						out[s.Name.Name] = Export{line: g.line(s.Pos())}
					}
				case *ast.ValueSpec:
					for _, n := range s.Names {
						if n.IsExported() {
							out[n.Name] = Export{line: g.line(n.Pos())}
						}
					}
				}
			}
		}
	}
	return out
}

// ExportedNames parses src and returns its exported top-level names, for
// telling a removed API from one moved to another file of the package.
func ExportedNames(path string, src []byte) map[string]bool {
	out := map[string]bool{}
	for k := range Exports(parseGo(path, src)) {
		out[k] = true
	}
	return out
}
