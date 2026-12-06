// Package report renders the evidence of a run for people (Markdown) and
// for agents (a bounded summary).
package report

import (
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Clean makes text from a repository safe to show: control characters,
// invalid UTF-8 and invisible format runes (such as bidi overrides that
// could disguise a file name) are written as escapes.
func Clean(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r == utf8.RuneError:
			b.WriteString(`�`)
		case r < 0x20 || r == 0x7f:
			fmt.Fprintf(&b, `\x%02x`, r)
		case !unicode.IsPrint(r) || unicode.Is(unicode.Cf, r):
			fmt.Fprintf(&b, `\u%04x`, r)
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

// md makes repository text safe as Markdown prose or a table cell: it is
// cleaned (so it holds no line breaks), then every character Markdown or
// HTML could act on in its place is escaped. Characters that cannot act
// where they stand are left alone, so names and hints read the same in a
// terminal as on GitHub: an underscore inside a word, a "<" that cannot
// start a tag or autolink, a "#" or ">" that does not start the text.
func md(s string) string {
	r := []rune(Clean(s))
	var b strings.Builder
	for i, c := range r {
		if mdActive(r, i) {
			b.WriteByte('\\')
		}
		b.WriteRune(c)
	}
	return b.String()
}

func mdActive(r []rune, i int) bool {
	at := func(j int) rune {
		if j < 0 || j >= len(r) {
			return ' '
		}
		return r[j]
	}
	word := func(c rune) bool { return unicode.IsLetter(c) || unicode.IsDigit(c) }
	switch r[i] {
	case '\\', '`', '*', '[', ']', '|', '~':
		return true
	case '_':
		// Inside a word an underscore never opens or closes emphasis.
		return !word(at(i-1)) || !word(at(i+1))
	case '#', '>':
		return i == 0 // a heading or a block quote
	case '&':
		// An entity reference: &name; or &#…;
		return unicode.IsLetter(at(i+1)) || at(i+1) == '#'
	case '<':
		// An HTML tag, comment or instruction starts with a letter, / ! or ?.
		if n := at(i + 1); unicode.IsLetter(n) || n == '/' || n == '!' || n == '?' {
			return true
		}
		// An autolink is <…> with no space or < inside.
		for j := i + 1; j < len(r); j++ {
			switch r[j] {
			case ' ', '<':
				return false
			case '>':
				return true
			}
		}
	}
	return false
}

// code renders repository text as an inline code span, fenced with more
// backticks than the longest run inside it.
func code(s string) string {
	s = Clean(s)
	longest, run := 0, 0
	for _, r := range s {
		if r == '`' {
			run++
			if run > longest {
				longest = run
			}
		} else {
			run = 0
		}
	}
	fence := strings.Repeat("`", longest+1)
	if longest > 0 {
		return fence + " " + s + " " + fence
	}
	return fence + s + fence
}

// shorten cuts s to at most n runes, marking the cut.
func shorten(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	r := []rune(s)
	return string(r[:n-1]) + "…"
}

func plural(n int, one, many string) string {
	if n == 1 {
		return fmt.Sprintf("%d %s", n, one)
	}
	return fmt.Sprintf("%d %s", n, many)
}
