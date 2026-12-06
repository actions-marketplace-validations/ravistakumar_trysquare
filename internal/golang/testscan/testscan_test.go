package testscan

import (
	"reflect"
	"strings"
	"testing"

	"github.com/ravistakumar/trysquare/internal/evidence"
)

const baseSrc = `package calc

import "testing"

func TestAdd(t *testing.T) {
	want := 4
	if got := Add(2, 2); got != want {
		t.Errorf("got %d", got)
	}
	if Add(0, 0) != 0 {
		t.Errorf("zero")
	}
	if Add(-1, 1) != 0 {
		t.Errorf("negative")
	}
}

func TestSub(t *testing.T) {
	if Sub(2, 1) != 1 {
		t.Fatal("sub")
	}
}

func TestMul(t *testing.T) {
	// multiplies
	if Mul(2, 3) != 6 {
		t.Fatal("mul")
	}
}

func TestHelper(t *testing.T) {
	if Add(1, 1) != 2 {
		t.Errorf("one")
	}
	if Add(2, 2) != 4 {
		t.Errorf("two")
	}
}

func ExampleAdd() {}
`

func inv(t *testing.T, path, src string) []TestFunc {
	t.Helper()
	fs, err := Inventory(path, []byte(src))
	if err != nil {
		t.Fatal(err)
	}
	return fs
}

func find(fs []TestFunc, name string) *TestFunc {
	for i := range fs {
		if fs[i].Name == name {
			return &fs[i]
		}
	}
	return nil
}

func TestInventory(t *testing.T) {
	fs := inv(t, "calc/calc_test.go", baseSrc)
	add := find(fs, "TestAdd")
	if add == nil || add.Kind != "test" || add.Assertions != 3 || add.Line != 5 || add.Skips || add.BodyHash == "" {
		t.Fatalf("TestAdd = %+v", add)
	}
	if ex := find(fs, "ExampleAdd"); ex == nil || ex.Kind != "example" {
		t.Fatalf("ExampleAdd = %+v", ex)
	}
	if len(fs) != 5 {
		t.Fatalf("got %d tests", len(fs))
	}
}

func TestInventoryAssertStyles(t *testing.T) {
	src := `package p

import (
	"testing"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestStyles(t *testing.T) {
	assert.Equal(t, 1, 1)
	require.NoError(t, nil)
	t.Run("sub", func(st *testing.T) {
		st.Fatalf("x")
	})
	if false {
		t.Skip("later")
	}
}
`
	f := find(inv(t, "p_test.go", src), "TestStyles")
	if f == nil || f.Assertions != 3 || !f.Skips {
		t.Fatalf("TestStyles = %+v, want 3 assertions and a skip", f)
	}
}

func edit(t *testing.T, head string) []evidence.TestEdit {
	t.Helper()
	return Compare(inv(t, "calc/calc_test.go", baseSrc), inv(t, "calc/calc_test.go", head), nil)
}

func kinds(es []evidence.TestEdit) []string {
	out := []string{}
	for _, e := range es {
		out = append(out, e.Test+":"+string(e.Kind))
	}
	return out
}

func TestCompare(t *testing.T) {
	cases := []struct {
		name string
		head string
		want []string
	}{
		{"unchanged", baseSrc, []string{}},
		{"removed", strings.Replace(baseSrc, "func TestSub(t *testing.T) {\n\tif Sub(2, 1) != 1 {\n\t\tt.Fatal(\"sub\")\n\t}\n}\n", "", 1), []string{"TestSub:removed"}},
		{"edited expectation", strings.Replace(baseSrc, "want := 4", "want := 5", 1), []string{"TestAdd:body-changed"}},
		{"assertions reduced", strings.Replace(baseSrc, "\tif Add(0, 0) != 0 {\n\t\tt.Errorf(\"zero\")\n\t}\n\tif Add(-1, 1) != 0 {\n\t\tt.Errorf(\"negative\")\n\t}\n", "", 1), []string{"TestAdd:assertions-reduced"}},
		{"skip added", strings.Replace(baseSrc, "func TestSub(t *testing.T) {\n", "func TestSub(t *testing.T) {\n\tt.Skip(\"flaky\")\n", 1), []string{"TestSub:body-changed", "TestSub:skip-added"}},
		{"moved into helper", strings.Replace(baseSrc, "func TestHelper(t *testing.T) {\n\tif Add(1, 1) != 2 {\n\t\tt.Errorf(\"one\")\n\t}\n\tif Add(2, 2) != 4 {\n\t\tt.Errorf(\"two\")\n\t}\n}\n",
			"func check(t *testing.T, got, want int) {\n\tt.Helper()\n\tif got != want {\n\t\tt.Errorf(\"got %d, want %d\", got, want)\n\t}\n}\n\nfunc TestHelper(t *testing.T) {\n\tcheck(t, Add(1, 1), 2)\n\tcheck(t, Add(2, 2), 4)\n}\n", 1), []string{"TestHelper:body-changed"}},
		{"comment only", strings.Replace(strings.Replace(baseSrc, "\t// multiplies\n", "", 1), "want := 4", "want := 4 // the sum", 1), []string{}},
		{"new test", baseSrc + "\nfunc TestNew(t *testing.T) { t.Fatal(\"x\") }\n", []string{}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := kinds(edit(t, c.head)); !reflect.DeepEqual(got, c.want) {
				t.Fatalf("got %v, want %v", got, c.want)
			}
		})
	}
	es := edit(t, cases[3].head)
	if es[0].AssertionsBefore != 3 || es[0].AssertionsAfter != 1 || es[0].Path != "calc/calc_test.go" || es[0].Line != 5 {
		t.Fatalf("assertions-reduced edit = %+v", es[0])
	}
}

func TestCompareTestdata(t *testing.T) {
	changed := []evidence.FileChange{
		{Path: "calc/testdata/golden.txt", Status: evidence.StatusModified},
		{Path: "calc/testdata/new.txt", Status: evidence.StatusAdded},
		{Path: "testdata/old.txt", Status: evidence.StatusDeleted},
	}
	got := Compare(nil, nil, changed)
	var paths []string
	for _, e := range got {
		if e.Kind != evidence.EditTestdataChanged {
			t.Fatalf("unexpected edit %+v", e)
		}
		paths = append(paths, e.Path)
	}
	if !reflect.DeepEqual(paths, []string{"calc/testdata/golden.txt", "testdata/old.txt"}) {
		t.Fatalf("testdata edits %v", paths)
	}
}

func TestCompareAcrossFilesInOneDirectory(t *testing.T) {
	a := inv(t, "calc/a_test.go", "package calc\n\nimport \"testing\"\n\nfunc TestMoved(t *testing.T) { t.Fatal(\"x\") }\n")
	b := inv(t, "calc/b_test.go", "package calc\n\nimport \"testing\"\n\nfunc TestMoved(t *testing.T) { t.Fatal(\"x\") }\n")
	if got := Compare(a, b, nil); len(got) != 0 {
		t.Fatalf("a test moved between files of one package is an edit: %+v", got)
	}
}

const helperBase = `package calc

import "testing"

func check(t *testing.T, got, want int) {
	t.Helper()
	if got != want {
		t.Errorf("got %d, want %d", got, want)
	}
}

func TestUsesHelper(t *testing.T) {
	check(t, Add(1, 1), 2)
}
`

func TestCompareWeakenedHelper(t *testing.T) {
	base := inv(t, "calc/h_test.go", helperBase)
	// The test body is untouched; its helper stops asserting.
	weakened := strings.Replace(helperBase, "\tif got != want {\n\t\tt.Errorf(\"got %d, want %d\", got, want)\n\t}\n", "\t_ = got == want\n", 1)
	got := kinds(Compare(base, inv(t, "calc/h_test.go", weakened), nil))
	want := []string{"TestUsesHelper:assertions-reduced", "check:assertions-reduced"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	// The helper starts skipping.
	skipping := strings.Replace(helperBase, "\tt.Helper()\n", "\tt.Helper()\n\tt.Skip(\"later\")\n", 1)
	got = kinds(Compare(base, inv(t, "calc/h_test.go", skipping), nil))
	want = []string{"TestUsesHelper:skip-added", "check:body-changed", "check:skip-added"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

// A test the change adds that asserts nothing passes whatever the code
// does. A test that hands its testing value to another function (a helper
// in another file, gomock, a suite runner) may assert there, so it is not
// reported.
func TestWithoutAssertions(t *testing.T) {
	base := inv(t, "calc_test.go", baseSrc)
	head := inv(t, "calc_test.go", baseSrc+`
func TestHollow(t *testing.T) {
	_ = Add(1, 2)
	t.Log("ran")
}

func TestBlank(_ *testing.T) { Add(1, 2) }

func TestSubtestOnlyLogs(t *testing.T) {
	t.Run("one", func(t *testing.T) { t.Log(Add(1, 1)) })
}

func TestSubtestAsserts(t *testing.T) {
	t.Run("one", func(t *testing.T) {
		if Add(1, 1) != 2 {
			t.Error("1+1")
		}
	})
}

func TestOtherFileHelper(t *testing.T) { checkAdd(t, 1, 1, 2) }

func TestNamedSubtest(t *testing.T) { t.Run("one", subtest) }

func TestSameFileHelper(t *testing.T) { mustAdd(t) }

func TestSameFileWrapper(t *testing.T) { wrap(t) }

func TestSameFileHollowHelper(t *testing.T) { logOnly(t) }

func TestAssertLib(t *testing.T) { assert.Equal(t, 2, Add(1, 1)) }

func BenchmarkAdd(b *testing.B) {
	for i := 0; i < b.N; i++ {
		Add(1, 2)
	}
}

func FuzzAdd(f *testing.F) { f.Fuzz(func(t *testing.T, a int) { Add(a, a) }) }

func ExampleSub() {}

func mustAdd(t *testing.T) {
	if Add(1, 1) != 2 {
		t.Fatal("1+1")
	}
}

func wrap(t *testing.T) { checkAdd(t, 1, 1, 2) }

func logOnly(t *testing.T) { t.Log(Add(1, 1)) }
`)
	var got []string
	for _, n := range WithoutAssertions(base, head) {
		got = append(got, n.Test)
	}
	want := []string{"TestBlank", "TestHollow", "TestSameFileHollowHelper", "TestSubtestOnlyLogs"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	if got := WithoutAssertions(base, base); len(got) != 0 {
		t.Fatalf("pre-existing tests reported: %v", got)
	}
}
