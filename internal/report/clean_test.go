package report

import "testing"

// md escapes only what Markdown or HTML would act on, so names and hints
// read the same in a terminal as on GitHub.
func TestMarkdownEscapesOnlyWhatMatters(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		{"session/session_test.go", "session/session_test.go"},
		{"run_20261206T054920Z_9c23", "run_20261206T054920Z_9c23"},
		{"No test tells < from <= here.", "No test tells < from <= here."},
		{"No test tells >= from > here.", "No test tells >= from > here."},
		{"wow! & done", "wow! & done"},
		{"a#b", "a#b"},
		// Still escaped: emphasis, HTML, autolinks, entities, tables, headings.
		{"_init_.go", `\_init\_.go`},
		{"a__b", `a\_\_b`},
		{"*x*", `\*x\*`},
		{"<img src=x>", `\<img src=x>`},
		{"</details>", `\</details>`},
		{"<!-- x -->", `\<!-- x -->`},
		{"<a@b.c>", `\<a@b.c>`},
		{"<=x@y.z>", `\<=x@y.z>`},
		{"&amp; &#60;", `\&amp; \&#60;`},
		{"a|b", `a\|b`},
		{"# h", `\# h`},
		{"> q", `\> q`},
		{"[x](y)", `\[x\](y)`},
		{"HEAD~1", `HEAD\~1`},
		{"a`b", "a\\`b"},
		{`a\b`, `a\\b`},
	} {
		if got := md(c.in); got != c.want {
			t.Errorf("md(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}
