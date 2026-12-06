package mutate

import (
	"fmt"
	"strings"
	"unicode/utf8"
)

// compact squeezes whitespace and shortens text for a one-line hint.
func compact(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if utf8.RuneCountInString(s) > 60 {
		r := []rune(s)
		s = string(r[:59]) + "…"
	}
	return s
}

// Hint says, in one sentence, what kind of test would kill the mutant.
func Hint(c Candidate) string {
	o, r := compact(c.Original), compact(c.Replacement)
	switch c.Operator {
	case OpBoundary:
		return fmt.Sprintf("No test tells %s from %s here. Add a case where the two sides are equal.", o, r)
	case OpNegate:
		return fmt.Sprintf("No test fails when %s becomes %s. Add cases for both outcomes of this comparison.", o, r)
	case OpErr:
		return "No test fails when this error is dropped. Add a case where the call fails and check that the error is returned."
	case OpLogical:
		return fmt.Sprintf("No test tells %s from %s here. Add a case where exactly one side is true.", o, r)
	case OpUnary:
		return fmt.Sprintf("No test fails when %s becomes %s. Add a case for the other branch.", o, r)
	case OpArith:
		return fmt.Sprintf("No test fails when %s becomes %s. Assert on the computed value, not only that the code ran.", o, r)
	case OpRemove:
		return "No test fails when this statement is skipped. Assert on its effect."
	}
	return ""
}
