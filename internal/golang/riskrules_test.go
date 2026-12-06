package golang

import (
	"strings"
	"testing"

	"github.com/ravistakumar/trysquare/internal/evidence"
)

const riskBase = `package p

import (
	"errors"
	"os"
)

type Store struct{}

var Default = &Store{}

func Open(name string) (*Store, error) {
	f, err := os.Open(name)
	if err != nil {
		return nil, err
	}
	f.Close()
	return &Store{}, nil
}

func (s *Store) Get(key string) (string, error) {
	if key == "" {
		return "", errors.New("empty")
	}
	return key, nil
}

func Helper() {}
`

// lineOf returns the 1-based line of the first line containing s.
func lineOf(src, s string) int {
	for i, l := range strings.Split(src, "\n") {
		if strings.Contains(l, s) {
			return i + 1
		}
	}
	panic("no line with " + s)
}

func TestAssessGo(t *testing.T) {
	cases := []struct {
		name   string
		head   string
		marker string // the changed line
		kind   string
		level  evidence.Level
		reason string
	}{
		{"concurrency go", strings.Replace(riskBase, "func Helper() {}", "func Helper() {\n\tgo func() {}()\n}", 1), "go func", "concurrency", evidence.LevelMedium, "concurrency change: races and deadlocks rarely show in tests"},
		{"concurrency channel", strings.Replace(riskBase, "func Helper() {}", "func Helper() {\n\tch := make(chan int, 1)\n\tch <- 1\n}", 1), "ch <- 1", "concurrency", evidence.LevelMedium, ""},
		{"concurrency sync", strings.Replace(riskBase, "type Store struct{}", "type Store struct{ mu sync.Mutex }", 1), "type Store", "concurrency", evidence.LevelMedium, ""},
		{"error check removed", strings.Replace(riskBase, "\tif err != nil {\n\t\treturn nil, err\n\t}\n", "", 1), "f.Close()", "error-check-removed", evidence.LevelHigh, "an error check was removed"},
		{"exported removed", strings.Replace(riskBase, "func Helper() {}", "", 1), "return key, nil", "exported-api-removed", evidence.LevelHigh, "exported API removed: callers may break (Helper)"},
		{"exported var removed", strings.Replace(riskBase, "var Default = &Store{}", "var defaultStore = &Store{}", 1), "defaultStore", "exported-api-removed", evidence.LevelHigh, "exported API removed: callers may break (Default)"},
		{"method changed", strings.Replace(riskBase, "Get(key string) (string, error)", "Get(key string, n int) (string, error)", 1), "Get(key", "exported-api-changed", evidence.LevelMedium, "exported API changed (Store.Get)"},
		{"dangerous import", strings.Replace(riskBase, "\"os\"\n", "\"os\"\n\t\"os/exec\"\n", 1), "os/exec", "dangerous-import", evidence.LevelHigh, "new use of os/exec"},
		{"sensitive import", strings.Replace(riskBase, "\"os\"\n", "\"os\"\n\t\"crypto/sha256\"\n", 1), "crypto/sha256", "sensitive-import", evidence.LevelMedium, "new use of crypto/sha256"},
		{"process exit", strings.Replace(riskBase, "func Helper() {}", "func Helper() {\n\tos.Exit(1)\n}", 1), "os.Exit", "process-exit", evidence.LevelMedium, "can stop the process"},
		{"panic", strings.Replace(riskBase, "func Helper() {}", "func Helper() {\n\tpanic(\"x\")\n}", 1), "panic(", "process-exit", evidence.LevelMedium, ""},
		{"file deletion", strings.Replace(riskBase, "func Helper() {}", "func Helper() {\n\t_ = os.RemoveAll(\"/tmp/x\")\n}", 1), "RemoveAll", "file-deletion", evidence.LevelMedium, "deletes files"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			l := lineOf(c.head, c.marker)
			fs := AssessGo("p/p.go", []byte(riskBase), []byte(c.head), []evidence.LineRange{{Start: l, End: l}})
			var got *evidence.Finding
			for i := range fs {
				if fs[i].Kind == c.kind {
					got = &fs[i]
				}
			}
			if got == nil {
				t.Fatalf("no %s finding in %+v", c.kind, fs)
			}
			if got.Level != c.level || got.Path != "p/p.go" || (c.reason != "" && got.Reason != c.reason) {
				t.Fatalf("finding %+v", got)
			}
		})
	}
}

func TestAssessGoNothing(t *testing.T) {
	head := strings.Replace(riskBase, "return key, nil", "return key + \"!\", nil", 1)
	l := lineOf(head, "key + ")
	if fs := AssessGo("p/p.go", []byte(riskBase), []byte(head), []evidence.LineRange{{Start: l, End: l}}); len(fs) != 0 {
		t.Fatalf("findings for a harmless change: %+v", fs)
	}
	// A concurrency construct on an unchanged line is not reported.
	head = strings.Replace(riskBase, "func Helper() {}", "func Helper() {\n\tgo func() {}()\n}", 1)
	if fs := AssessGo("p/p.go", []byte(riskBase), []byte(head), nil); len(fs) != 0 {
		t.Fatalf("findings on unchanged lines: %+v", fs)
	}
}

func TestAssessGoAddedFile(t *testing.T) {
	src := "package p\n\nimport \"unsafe\"\n\nvar Size = unsafe.Sizeof(0)\n"
	fs := AssessGo("p/new.go", nil, []byte(src), []evidence.LineRange{{Start: 1, End: 5}})
	if len(fs) != 1 || fs[0].Kind != "dangerous-import" || fs[0].Reason != "new use of unsafe" || fs[0].Level != evidence.LevelHigh {
		t.Fatalf("findings %+v", fs)
	}
}
