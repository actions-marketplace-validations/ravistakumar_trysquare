package golang

import (
	"reflect"
	"strings"
	"testing"
)

func TestParseProfile(t *testing.T) {
	ws := &Workspace{Root: "/r", Packages: []*Package{
		{ImportPath: "example.com/m", Dir: "."},
		{ImportPath: "example.com/m/calc", Dir: "calc"},
	}}
	profile := `mode: set
example.com/m/calc/calc.go:3.30,5.16 2 1
example.com/m/calc/calc.go:5.16,7.3 1 0
example.com/m/calc/calc.go:8.2,8.10 1 0
example.com/m/main.go:4.13,6.2 1 1
example.com/other/x.go:1.1,2.2 1 1
`
	got, err := ParseProfile(strings.NewReader(profile), ws)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]map[int]bool{
		"calc/calc.go": {3: true, 4: true, 5: true, 6: false, 7: false, 8: false},
		"main.go":      {4: true, 5: true, 6: true},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v\nwant %v", got, want)
	}
	if _, err := ParseProfile(strings.NewReader("mode: set\nnot a line\n"), ws); err == nil {
		t.Fatal("a malformed profile line was accepted")
	}
}
