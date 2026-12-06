package mutate

import (
	"bytes"
	"fmt"
	"go/parser"
	"go/token"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/ravistakumar/trysquare/internal/evidence"
)

type triple struct{ Op, Orig, Repl string }

// target returns the source of a file whose function body holds body, and
// the line of body's line marked with "// target".
func target(body string) (string, int) {
	src := "package p\n\nimport (\n\t\"log\"\n\t\"time\"\n)\n\nvar _ = log.Print\nvar _ = time.Sleep\n\nfunc F(a, b, n int, ok bool, s string, d time.Duration) (int, error) {\n" + body + "\n\treturn 0, nil\n}\n"
	for i, l := range strings.Split(src, "\n") {
		if strings.Contains(l, "// target") {
			return src, i + 1
		}
	}
	panic("no target line in " + body)
}

func triples(cs []Candidate) []triple {
	out := []triple{}
	for _, c := range cs {
		out = append(out, triple{c.Operator, c.Original, c.Replacement})
	}
	return out
}

func TestOperators(t *testing.T) {
	cases := []struct {
		name string
		body string
		want []triple
	}{
		{"less", "\tif a < b { // target\n\t}", []triple{{"ROR_BOUNDARY", "<", "<="}}},
		{"greater-equal", "\tif a >= b { // target\n\t}", []triple{{"ROR_BOUNDARY", ">=", ">"}}},
		{"equal", "\t_ = a == b // target", []triple{{"ROR_NEGATE", "==", "!="}}},
		{"err", "\tvar err error\n\treturn a, err // target", []triple{{"ERR", "err", "nil"}}},
		{"or", "\t_ = ok || a > 0 // target", []triple{{"ROR_BOUNDARY", ">", ">="}, {"LCR", "||", "&&"}}},
		{"not", "\t_ = !ok // target", []triple{{"UOI", "!ok", "ok"}}},
		{"negate", "\t_ = -n // target", []triple{{"UOI", "-n", "n"}}},
		{"add", "\t_ = a + b // target", []triple{{"AOR", "+", "-"}}},
		{"mul", "\t_ = a * b // target", []triple{{"AOR", "*", "/"}}},
		{"rem", "\t_ = a % b // target", []triple{{"AOR", "%", "*"}}},
		{"mul-assign", "\tx := 1\n\tx *= 2 // target\n\t_ = x", []triple{{"AOR", "*=", "/="}, {"SBR", "x *= 2", "if false { x *= 2 }"}}},
		{"inc", "\tx := 1\n\tx++ // target\n\t_ = x", []triple{{"AOR", "++", "--"}}},
		{"call", "\tg := func(int) {}\n\tg(a) // target", []triple{{"SBR", "g(a)", "if false { g(a) }"}}},
		{"plain assign", "\tx := 1\n\tx = a // target\n\t_ = x", []triple{{"SBR", "x = a", "if false { x = a }"}}},
		{"define is not removed", "\tx := a + b // target\n\t_ = x", []triple{{"AOR", "+", "-"}}},
		{"if init is not removed", "\tvar err error\n\tf := func() error { return nil }\n\tif err = f(); err != nil { // target\n\t\treturn 0, err\n\t}", []triple{{"ROR_NEGATE", "!=", "=="}}},
		{"array length", "\tconst N = 2\n\tvar arr [N + 1]int // target\n\t_ = arr", []triple{}},
		{"local type", "\tconst N = 2\n\ttype T [N + 1]int // target\n\tvar _ T", []triple{}},
		{"const", "\tconst c = 1 + 2 // target\n\t_ = c", []triple{}},
		{"for post", "\tfor i := 0; i < n; i++ { // target\n\t}", []triple{{"ROR_BOUNDARY", "<", "<="}}},
		{"defer", "\tg := func(int) {}\n\tdefer g(a + b) // target", []triple{}},
		{"go", "\tg := func(int) {}\n\tgo g(a + b) // target", []triple{}},
		{"condition-less for", "\ti := 0\n\tfor {\n\t\ti++ // target\n\t\tif i > n {\n\t\t\tbreak\n\t\t}\n\t}", []triple{}},
		{"string concat", "\t_ = \"a\" + s // target", []triple{}},
		{"string concat chain", "\t_ = s + \"a\" + s // target", []triple{}},
		{"make", "\t_ = make([]byte, n+1) // target", []triple{}},
		{"len", "\t_ = len(s) + 1 // target", []triple{{"AOR", "+", "-"}}},
		{"len args", "\t_ = cap(make([]int, n*2)) // target", []triple{}},
		{"log", "\tlog.Printf(\"%d\", a+b) // target", []triple{}},
		{"testing receiver", "\tvar t interface{ Logf(string, ...any) }\n\tt.Logf(\"%d\", a+b) // target", []triple{}},
		{"logger field", "\tvar srv struct{ logger interface{ Info(...any) } }\n\tsrv.logger.Info(a + b) // target", []triple{}},
		{"testing helper", "\tvar t interface{ Helper() }\n\tt.Helper() // target", []triple{}},
		{"login is not logging", "\tvar s struct{ login interface{ Check(int) } }\n\ts.login.Check(a + b) // target", []triple{{"AOR", "+", "-"}, {"SBR", "s.login.Check(a + b)", "if false { s.login.Check(a + b) }"}}},
		{"catalog is not logging", "\tvar catalog interface{ Add(int) }\n\tcatalog.Add(a + b) // target", []triple{{"AOR", "+", "-"}, {"SBR", "catalog.Add(a + b)", "if false { catalog.Add(a + b) }"}}},
		{"f is not always testing", "\tvar f interface{ Write(int) }\n\tf.Write(a + b) // target", []triple{{"AOR", "+", "-"}, {"SBR", "f.Write(a + b)", "if false { f.Write(a + b) }"}}},
		{"tracer field", "\tvar s struct{ tracer interface{ Start(int) } }\n\ts.tracer.Start(a + b) // target", []triple{}},
		{"sleep", "\ttime.Sleep(d * 2) // target", []triple{}},
		{"grow", "\tvar sb strings.Builder\n\tsb.Grow(n + 1) // target", []triple{}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			src, line := target(tc.body)
			res := Candidates("p/f.go", []byte(src), []evidence.LineRange{{Start: line, End: line}})
			if res.Skipped != "" {
				t.Fatalf("skipped: %s\n%s", res.Skipped, src)
			}
			got := triples(res.Candidates[line])
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("line %d: got %v, want %v\n%s", line, got, tc.want, src)
			}
			for l := range res.Candidates {
				if l != line {
					t.Errorf("candidates on unchanged line %d", l)
				}
			}
		})
	}
}

func TestOneLineManyCandidates(t *testing.T) {
	src := "package p\n\nfunc In(x, lo, hi int) bool {\n\treturn x >= lo && x <= hi\n}\n"
	res := Candidates("p.go", []byte(src), []evidence.LineRange{{Start: 4, End: 4}})
	want := []triple{{"ROR_BOUNDARY", ">=", ">"}, {"ROR_BOUNDARY", "<=", "<"}, {"LCR", "&&", "||"}}
	if got := triples(res.Candidates[4]); !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	c := res.Candidates[4][0]
	if c.Line != 4 || c.Col != 11 || c.EndLine != 4 || c.EndCol != 13 || src[c.Start:c.End] != ">=" || c.Func != "In" {
		t.Fatalf("position wrong: %+v", c)
	}
}

func TestAtMostThreePerLine(t *testing.T) {
	src := "package p\n\nfunc F(a, b, c, d int) bool {\n\treturn a < b && b < c && c < d && a != d\n}\n"
	res := Candidates("p.go", []byte(src), []evidence.LineRange{{Start: 4, End: 4}})
	want := []triple{{"ROR_BOUNDARY", "<", "<="}, {"ROR_BOUNDARY", "<", "<="}, {"ROR_BOUNDARY", "<", "<="}}
	if got := triples(res.Candidates[4]); !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestFuncNames(t *testing.T) {
	src := "package p\n\ntype T struct{}\ntype G[X any] struct{}\n\nfunc (t *T) M(a int) int {\n\tf := func() int { return a + 1 }\n\treturn f()\n}\n\nfunc (g G[X]) N(a int) int { return a + 1 }\n\nvar V = func(a int) int { return a + 1 }\n"
	res := Candidates("p.go", []byte(src), []evidence.LineRange{{Start: 1, End: 20}})
	got := map[int]string{}
	for line, cs := range res.Candidates {
		got[line] = cs[0].Func
	}
	want := map[int]string{7: "T.M", 11: "G.N", 13: ""}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("funcs %v, want %v", got, want)
	}
}

func TestSampleInvariants(t *testing.T) {
	src, err := os.ReadFile("testdata/sample.go.txt")
	if err != nil {
		t.Fatal(err)
	}
	n := bytes.Count(src, []byte("\n"))
	res := Candidates("sample.go", src, []evidence.LineRange{{Start: 1, End: n + 1}})
	if res.Skipped != "" {
		t.Fatal(res.Skipped)
	}
	total := 0
	ops := map[string]int{}
	ids := map[string]bool{}
	for line, cs := range res.Candidates {
		if len(cs) > 3 {
			t.Errorf("line %d has %d candidates", line, len(cs))
		}
		for _, c := range cs {
			total++
			ops[c.Operator]++
			if ids[c.ID] {
				t.Errorf("duplicate id %s", c.ID)
			}
			ids[c.ID] = true
			if string(src[c.Start:c.End]) != c.Original {
				t.Fatalf("%s: src[Start:End] = %q, Original %q", c.ID, src[c.Start:c.End], c.Original)
			}
			out := Apply(src, c)
			if bytes.Count(out, []byte("\n")) != n {
				t.Errorf("%s (%s %q→%q) changes the line count", c.ID, c.Operator, c.Original, c.Replacement)
			}
			if !bytes.Equal(out[:c.Start], src[:c.Start]) || !bytes.Equal(out[c.Start+len(c.Replacement):], src[c.End:]) {
				t.Errorf("%s changes bytes outside [Start, End)", c.ID)
			}
			if _, err := parser.ParseFile(token.NewFileSet(), "m.go", out, 0); err != nil {
				t.Errorf("%s (%s %q→%q) does not parse: %v", c.ID, c.Operator, c.Original, c.Replacement, err)
			}
			if !strings.HasPrefix(c.ID, "m_") || len(c.ID) != 14 {
				t.Errorf("bad id %q", c.ID)
			}
		}
	}
	if total < 60 {
		t.Errorf("only %d candidates in the sample", total)
	}
	for _, op := range []string{"ROR_BOUNDARY", "ROR_NEGATE", "ERR", "LCR", "UOI", "AOR", "SBR"} {
		if ops[op] == 0 {
			t.Errorf("sample yields no %s candidate", op)
		}
	}
}

func ids(t *testing.T, src string, fn string) map[string]bool {
	t.Helper()
	res := Candidates("p.go", []byte(src), []evidence.LineRange{{Start: 1, End: 200}})
	out := map[string]bool{}
	for _, cs := range res.Candidates {
		for _, c := range cs {
			if c.Func == fn {
				out[c.ID] = true
			}
		}
	}
	return out
}

func TestIDStability(t *testing.T) {
	targetFn := "func Target(a, b int) int {\n\tif a < b {\n\t\treturn a + b\n\t}\n\tif a < 0 {\n\t\treturn -a\n\t}\n\treturn a * b\n}\n"
	before := "package p\n\n" + targetFn
	after := "package p\n\nfunc Other(x int) int {\n\tif x < 1 {\n\t\treturn x + 1\n\t}\n\treturn x\n}\n\n" + targetFn
	a, b := ids(t, before, "Target"), ids(t, after, "Target")
	if len(a) == 0 || !reflect.DeepEqual(a, b) {
		t.Fatalf("ids changed after adding a function above:\n%v\n%v", a, b)
	}
	changed := strings.Replace(before, "if a < b {", "if a > b {", 1)
	c := ids(t, changed, "Target")
	if reflect.DeepEqual(a, c) {
		t.Fatalf("changing the target expression left every id unchanged")
	}
}

func TestSuppressionAndSkips(t *testing.T) {
	src := "package p\n\nfunc F(a, b int) bool {\n\treturn a < b // trysquare:ignore flaky clock\n}\n"
	res := Candidates("p.go", []byte(src), []evidence.LineRange{{Start: 4, End: 4}})
	if len(res.Candidates[4]) != 0 {
		t.Fatalf("suppressed line has candidates: %v", res.Candidates[4])
	}
	if want := []Suppression{{Line: 4, Reason: "flaky clock"}}; !reflect.DeepEqual(res.Suppressions, want) {
		t.Fatalf("suppressions %v, want %v", res.Suppressions, want)
	}
	gen := "// Code generated by stringer. DO NOT EDIT.\n\npackage p\n\nfunc F(a, b int) bool { return a < b }\n"
	if res := Candidates("p.go", []byte(gen), []evidence.LineRange{{Start: 5, End: 5}}); res.Skipped != "generated" {
		t.Fatalf("generated file: Skipped = %q", res.Skipped)
	}
	cgo := "package p\n\nimport \"C\"\n\nfunc F(a, b int) bool { return a < b }\n"
	if res := Candidates("p.go", []byte(cgo), []evidence.LineRange{{Start: 5, End: 5}}); res.Skipped != "cgo" {
		t.Fatalf("cgo file: Skipped = %q", res.Skipped)
	}
	if res := Candidates("p.go", []byte("package p\nfunc {"), nil); !strings.HasPrefix(res.Skipped, "parse error: ") {
		t.Fatalf("broken file: Skipped = %q", res.Skipped)
	}
}

func TestHints(t *testing.T) {
	cases := map[Candidate]string{
		{Operator: "ROR_BOUNDARY", Original: "<", Replacement: "<="}:  "No test tells < from <= here. Add a case where the two sides are equal.",
		{Operator: "ROR_NEGATE", Original: "==", Replacement: "!="}:   "No test fails when == becomes !=. Add cases for both outcomes of this comparison.",
		{Operator: "ERR", Original: "err", Replacement: "nil"}:        "No test fails when this error is dropped. Add a case where the call fails and check that the error is returned.",
		{Operator: "LCR", Original: "&&", Replacement: "||"}:          "No test tells && from || here. Add a case where exactly one side is true.",
		{Operator: "UOI", Original: "!ok", Replacement: "ok"}:         "No test fails when !ok becomes ok. Add a case for the other branch.",
		{Operator: "AOR", Original: "+", Replacement: "-"}:            "No test fails when + becomes -. Assert on the computed value, not only that the code ran.",
		{Operator: "SBR", Original: "x = 1", Replacement: "if false"}: "No test fails when this statement is skipped. Assert on its effect.",
	}
	for c, want := range cases {
		if got := Hint(c); got != want {
			t.Errorf("Hint(%s) = %q, want %q", c.Operator, got, want)
		}
	}
	long := Candidate{Operator: "UOI", Original: "!(a &&\n\t\tb && cccccccccccccccccccccccccccccccccccccccccccccccccccccc)", Replacement: "x"}
	if h := Hint(long); strings.Contains(h, "\n") || len(h) > 200 {
		t.Errorf("long hint not compacted: %q", h)
	}
	_ = fmt.Sprint
}

func TestWords(t *testing.T) {
	cases := map[string][]string{
		"login": {"login"}, "reqLogger": {"req", "logger"}, "HTTPLog": {"http", "log"},
		"request_log": {"request", "log"}, "catalog": {"catalog"}, "statsD2": {"stats", "d2"},
	}
	for in, want := range cases {
		if got := words(in); !reflect.DeepEqual(got, want) {
			t.Errorf("words(%q) = %v, want %v", in, got, want)
		}
	}
}
