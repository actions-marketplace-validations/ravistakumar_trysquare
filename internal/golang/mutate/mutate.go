// Package mutate proposes small faults (mutants) on changed lines of a Go
// file and applies them. It is pure: source in, candidates out. It uses only
// the syntax tree, never type information, so it is fast and cannot fail on
// code that does not type-check; a mutant that does not compile is caught
// when it is built.
package mutate

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"sort"
	"strings"
	"unicode"

	"github.com/ravistakumar/trysquare/internal/evidence"
)

// Operators, in priority order.
const (
	OpBoundary = "ROR_BOUNDARY"
	OpNegate   = "ROR_NEGATE"
	OpErr      = "ERR"
	OpLogical  = "LCR"
	OpUnary    = "UOI"
	OpArith    = "AOR"
	OpRemove   = "SBR"
)

var priority = map[string]int{OpBoundary: 0, OpNegate: 1, OpErr: 2, OpLogical: 3, OpUnary: 4, OpArith: 5, OpRemove: 6}

// MaxPerLine is how many candidates a line keeps, in priority order. The
// first is run; the others replace it if it does not compile.
const MaxPerLine = 3

// Candidate is one proposed mutant.
type Candidate struct {
	Operator                   string
	Path                       string
	Func                       string // "Name", "Recv.Name", or "" at package level
	Line, Col, EndLine, EndCol int    // 1-based; EndCol exclusive
	Start, End                 int    // byte offsets of Original in src
	Original, Replacement      string
	ID                         string
}

// Suppression is a line marked with a trysquare:ignore comment.
type Suppression struct {
	Line   int
	Reason string
}

// FileResult is what Candidates found in one file.
type FileResult struct {
	Candidates   map[int][]Candidate // by line, at most MaxPerLine each, in priority order
	Suppressions []Suppression
	Skipped      string // why the whole file was skipped, if it was
}

const ignoreMarker = "trysquare:ignore"

// Candidates proposes mutants for the nodes of path that start on one of
// the given lines.
func Candidates(path string, src []byte, lines []evidence.LineRange) FileResult {
	res := FileResult{Candidates: map[int][]Candidate{}}
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, path, src, parser.ParseComments|parser.SkipObjectResolution)
	if err != nil {
		res.Skipped = "parse error: " + err.Error()
		return res
	}
	if ast.IsGenerated(f) {
		res.Skipped = "generated"
		return res
	}
	for _, imp := range f.Imports {
		if imp.Path.Value == `"C"` {
			res.Skipped = "cgo"
			return res
		}
	}

	suppressed := map[int]bool{}
	for _, cg := range f.Comments {
		for _, c := range cg.List {
			i := strings.Index(c.Text, ignoreMarker)
			if i < 0 {
				continue
			}
			reason := strings.TrimSpace(strings.TrimSuffix(c.Text[i+len(ignoreMarker):], "*/"))
			line := fset.PositionFor(c.Pos(), false).Line
			suppressed[line] = true
			res.Suppressions = append(res.Suppressions, Suppression{Line: line, Reason: reason})
		}
	}
	sort.Slice(res.Suppressions, func(i, j int) bool { return res.Suppressions[i].Line < res.Suppressions[j].Line })

	w := &walker{fset: fset, tf: fset.File(f.Pos()), src: src, path: path}
	for _, d := range f.Decls {
		switch d := d.(type) {
		case *ast.FuncDecl:
			if d.Body != nil {
				w.body(d.Body, funcName(d))
			}
		case *ast.GenDecl:
			if d.Tok != token.VAR {
				continue
			}
			ast.Inspect(d, func(n ast.Node) bool {
				if fl, ok := n.(*ast.FuncLit); ok {
					w.body(fl.Body, "")
					return false
				}
				return true
			})
		}
	}

	// IDs: number each candidate among earlier ones of the same function,
	// operator and text, so edits elsewhere leave it unchanged.
	sort.SliceStable(w.all, func(i, j int) bool { return w.all[i].Start < w.all[j].Start })
	seen := map[string]int{}
	for i := range w.all {
		c := &w.all[i]
		k := c.Func + "\x00" + c.Operator + "\x00" + c.Original
		occ := seen[k]
		seen[k]++
		sum := sha256.Sum256([]byte(fmt.Sprintf("%s|%s|%s|%s|%s|%d", c.Path, c.Func, c.Operator, c.Original, c.Replacement, occ)))
		c.ID = "m_" + hex.EncodeToString(sum[:])[:12]
	}

	changed := map[int]bool{}
	for _, l := range evidence.Lines(lines) {
		changed[l] = true
	}
	for _, c := range w.all {
		if changed[c.Line] && !suppressed[c.Line] {
			res.Candidates[c.Line] = append(res.Candidates[c.Line], c)
		}
	}
	for line, cs := range res.Candidates {
		sort.SliceStable(cs, func(i, j int) bool {
			if priority[cs[i].Operator] != priority[cs[j].Operator] {
				return priority[cs[i].Operator] < priority[cs[j].Operator]
			}
			return cs[i].Col < cs[j].Col
		})
		if len(cs) > MaxPerLine {
			cs = cs[:MaxPerLine]
		}
		res.Candidates[line] = cs
	}
	return res
}

// Apply returns src with the candidate's replacement spliced in. The line
// count is unchanged: no replacement adds a newline that Original lacks.
func Apply(src []byte, c Candidate) []byte {
	out := make([]byte, 0, len(src)-(c.End-c.Start)+len(c.Replacement))
	out = append(out, src[:c.Start]...)
	out = append(out, c.Replacement...)
	return append(out, src[c.End:]...)
}

func funcName(d *ast.FuncDecl) string {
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

type walker struct {
	fset *token.FileSet
	tf   *token.File
	src  []byte
	path string
	all  []Candidate
}

// body walks one function body, proposing candidates.
func (w *walker) body(b *ast.BlockStmt, fn string) {
	var stack []ast.Node
	loopStmts := map[ast.Stmt]bool{} // statements directly in a condition-less for body
	ast.Inspect(b, func(n ast.Node) bool {
		if n == nil {
			stack = stack[:len(stack)-1]
			return true
		}
		var parent ast.Node
		if len(stack) > 0 {
			parent = stack[len(stack)-1]
		}
		if skipSubtree(n, parent) {
			return false
		}
		if fs, ok := n.(*ast.ForStmt); ok && fs.Cond == nil {
			for _, s := range fs.Body.List {
				loopStmts[s] = true
			}
		}
		stack = append(stack, n)
		if inner := innermostStmt(stack); inner != nil && loopStmts[inner] {
			return true // may be the only way out of an endless loop
		}
		w.propose(n, parent, fn)
		return true
	})
}

func innermostStmt(stack []ast.Node) ast.Stmt {
	for i := len(stack) - 1; i >= 0; i-- {
		if s, ok := stack[i].(ast.Stmt); ok {
			if _, block := s.(*ast.BlockStmt); block {
				return nil
			}
			return s
		}
	}
	return nil
}

// skipSubtree reports nodes whose subtree is never mutated.
func skipSubtree(n, parent ast.Node) bool {
	switch n := n.(type) {
	case *ast.ArrayType, *ast.StructType, *ast.FuncType, *ast.InterfaceType, *ast.MapType, *ast.ChanType:
		return true
	case *ast.GenDecl:
		return n.Tok == token.CONST || n.Tok == token.TYPE
	case *ast.DeferStmt, *ast.GoStmt:
		return true
	case *ast.CallExpr:
		if id, ok := n.Fun.(*ast.Ident); ok && (id.Name == "make" || id.Name == "len" || id.Name == "cap") {
			return true
		}
		return arid(n)
	}
	if fs, ok := parent.(*ast.ForStmt); ok && fs.Post != nil && n == ast.Node(fs.Post) {
		return true
	}
	return false
}

// aridReceivers are package or variable names whose every call is noise.
var aridReceivers = map[string]bool{"log": true, "slog": true}

// testingReceivers are the usual names of *testing.T, B, TB and F; only
// their reporting methods are noise (f.Write on a file is not).
var testingReceivers = map[string]bool{"t": true, "b": true, "tb": true, "f": true}

var testingMethods = map[string]bool{
	"Helper": true, "Log": true, "Logf": true, "Error": true, "Errorf": true,
	"Fatal": true, "Fatalf": true, "Fail": true, "FailNow": true,
	"Skip": true, "Skipf": true, "SkipNow": true,
}

// aridWords are words of a receiver's name that mark logging, metrics or
// tracing: "log" in reqLog or request_log, but not in login or catalog.
var aridWords = map[string]bool{
	"log": true, "logs": true, "logger": true, "slog": true,
	"metric": true, "metrics": true, "stats": true, "statsd": true,
	"trace": true, "tracer": true, "tracing": true, "span": true,
}

// words splits an identifier into lower-case words at underscores and
// case changes: "reqLogger" -> req, logger; "HTTPLog" -> http, log.
func words(id string) []string {
	var out []string
	rs := []rune(id)
	start := 0
	flush := func(end int) {
		if end > start {
			out = append(out, strings.ToLower(string(rs[start:end])))
		}
		start = end
	}
	for i, r := range rs {
		switch {
		case r == '_':
			flush(i)
			start = i + 1
		case i > start && unicode.IsUpper(r) &&
			(unicode.IsLower(rs[i-1]) || unicode.IsDigit(rs[i-1]) || (i+1 < len(rs) && unicode.IsLower(rs[i+1]))):
			flush(i)
		}
	}
	flush(len(rs))
	return out
}

// arid reports calls whose effect tests rarely observe: logging, metrics,
// tracing, capacity hints, sleeps.
func arid(c *ast.CallExpr) bool {
	sel, ok := c.Fun.(*ast.SelectorExpr)
	if !ok {
		return false
	}
	if sel.Sel.Name == "Grow" || sel.Sel.Name == "Reserve" {
		return true
	}
	var recv string
	switch x := sel.X.(type) {
	case *ast.Ident:
		recv = x.Name
		if aridReceivers[recv] || (testingReceivers[recv] && testingMethods[sel.Sel.Name]) || (recv == "time" && sel.Sel.Name == "Sleep") || (recv == "runtime" && sel.Sel.Name == "Gosched") {
			return true
		}
	case *ast.SelectorExpr:
		recv = x.Sel.Name
	case *ast.CallExpr:
		return arid(x)
	}
	for _, w := range words(recv) {
		if aridWords[w] {
			return true
		}
	}
	return false
}

// stringy reports an expression built from a string literal with +.
func stringy(e ast.Expr) bool {
	switch x := e.(type) {
	case *ast.BasicLit:
		return x.Kind == token.STRING
	case *ast.ParenExpr:
		return stringy(x.X)
	case *ast.BinaryExpr:
		return x.Op == token.ADD && (stringy(x.X) || stringy(x.Y))
	}
	return false
}

var swaps = map[token.Token]struct {
	op   string
	repl token.Token
}{
	token.LSS: {OpBoundary, token.LEQ}, token.LEQ: {OpBoundary, token.LSS},
	token.GTR: {OpBoundary, token.GEQ}, token.GEQ: {OpBoundary, token.GTR},
	token.EQL: {OpNegate, token.NEQ}, token.NEQ: {OpNegate, token.EQL},
	token.LAND: {OpLogical, token.LOR}, token.LOR: {OpLogical, token.LAND},
	token.ADD: {OpArith, token.SUB}, token.SUB: {OpArith, token.ADD},
	token.MUL: {OpArith, token.QUO}, token.QUO: {OpArith, token.MUL},
	token.REM:        {OpArith, token.MUL},
	token.ADD_ASSIGN: {OpArith, token.SUB_ASSIGN}, token.SUB_ASSIGN: {OpArith, token.ADD_ASSIGN},
	token.MUL_ASSIGN: {OpArith, token.QUO_ASSIGN}, token.QUO_ASSIGN: {OpArith, token.MUL_ASSIGN},
	token.INC: {OpArith, token.DEC}, token.DEC: {OpArith, token.INC},
}

func (w *walker) add(op, fn string, start, end int, repl string) {
	p := w.fset.PositionFor(w.tf.Pos(start), false)
	q := w.fset.PositionFor(w.tf.Pos(end), false)
	w.all = append(w.all, Candidate{
		Operator: op, Path: w.path, Func: fn,
		Line: p.Line, Col: p.Column, EndLine: q.Line, EndCol: q.Column,
		Start: start, End: end, Original: string(w.src[start:end]), Replacement: repl,
	})
}

func (w *walker) off(p token.Pos) int { return w.tf.Offset(p) }

// token swaps a token at pos for its replacement.
func (w *walker) swap(fn string, pos token.Pos, tok token.Token, skipAdd bool) {
	s, ok := swaps[tok]
	if !ok || (skipAdd && (tok == token.ADD || tok == token.SUB || tok == token.ADD_ASSIGN || tok == token.SUB_ASSIGN)) {
		return
	}
	start := w.off(pos)
	w.add(s.op, fn, start, start+len(tok.String()), s.repl.String())
}

// inStmtList reports whether a statement sits in a statement list, where
// wrapping it in "if false { }" is valid.
func inStmtList(parent ast.Node) bool {
	switch parent.(type) {
	case *ast.BlockStmt, *ast.CaseClause, *ast.CommClause:
		return true
	}
	return false
}

func allBlank(es []ast.Expr) bool {
	for _, e := range es {
		if id, ok := e.(*ast.Ident); !ok || id.Name != "_" {
			return false
		}
	}
	return true
}

func (w *walker) remove(fn string, s ast.Stmt) {
	start, end := w.off(s.Pos()), w.off(s.End())
	w.add(OpRemove, fn, start, end, "if false { "+string(w.src[start:end])+" }")
}

func (w *walker) propose(n, parent ast.Node, fn string) {
	switch n := n.(type) {
	case *ast.BinaryExpr:
		w.swap(fn, n.OpPos, n.Op, n.Op == token.ADD && (stringy(n.X) || stringy(n.Y)))
	case *ast.UnaryExpr:
		if n.Op == token.NOT || n.Op == token.SUB {
			start := w.off(n.OpPos)
			w.add(OpUnary, fn, start, w.off(n.X.End()), string(w.src[w.off(n.X.Pos()):w.off(n.X.End())]))
		}
	case *ast.ReturnStmt:
		if k := len(n.Results); k > 0 {
			if id, ok := n.Results[k-1].(*ast.Ident); ok && id.Name == "err" {
				start := w.off(id.Pos())
				w.add(OpErr, fn, start, start+len("err"), "nil")
			}
		}
	case *ast.AssignStmt:
		if n.Tok != token.ASSIGN && n.Tok != token.DEFINE {
			stringRHS := len(n.Rhs) == 1 && stringy(n.Rhs[0])
			w.swap(fn, n.TokPos, n.Tok, stringRHS)
		}
		if n.Tok != token.DEFINE && inStmtList(parent) && !allBlank(n.Lhs) {
			w.remove(fn, n)
		}
	case *ast.IncDecStmt:
		w.swap(fn, n.TokPos, n.Tok, false)
	case *ast.ExprStmt:
		if call, ok := n.X.(*ast.CallExpr); ok && inStmtList(parent) && !arid(call) {
			w.remove(fn, n)
		}
	}
}
