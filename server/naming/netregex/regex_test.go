package netregex

import (
	"strings"
	"testing"
	"time"
)

func TestDotNetSemantics(t *testing.T) {
	// unnamed groups are numbered before named ones
	re := MustCompile(`(?<n>a)(b)(c)`, None)
	m := re.Match("abc")
	if m.Group(1).Value != "b" || m.Group(2).Value != "c" || m.Group(3).Value != "a" || m.Named("n").Value != "a" || re.GroupCount() != 4 {
		t.Errorf("numbering: %q %q %q", m.Group(1).Value, m.Group(2).Value, m.Group(3).Value)
	}
	// lookbehind, lookahead, atomic groups, class with leading ]
	cases := []struct {
		pat, in string
		opts    Options
		want    bool
	}{
		{`(?<=\])x`, "]x", None, true},
		{`(?<=\])x`, ")x", None, false},
		{`(?<!ch(?:apter) )(?<part>[0-9]+)$`, "chapter 12", None, true}, // matches "2", like .NET
		{`(?<!ch(?:apter) )(?<part>[0-9]+)$`, "part 12", None, true},
		{`^(?>\d+)5`, "12345", None, false},
		{`[][ ._-]x`, "]x", None, true},
		{`[^]]+`, "]]", None, false},
		{`SEASON`, "season", IgnoreCase, true},
		{`[Сс]езон`, "СЕЗОН", IgnoreCase, true},
		{`a{2,3}b`, "aab", None, true},
		{`a{2,3}b`, "ab", None, false},
		{`x{`, "x{", None, true},
	}
	for _, c := range cases {
		if got := MustCompile(c.pat, c.opts).IsMatch(c.in); got != c.want {
			t.Errorf("%q on %q: got %v", c.pat, c.in, got)
		}
	}
	if got := MustCompile(`((?<a>[^\._]{2,})[\._]*)|([\._](?<b>[^\._]{2,}))`, None).Replace("The.Show.P.I", "${a} ${b}"); got != "The Show P.I" {
		t.Errorf("replace %q", got)
	}
	if got := MustCompile(`[ ._\-\[\]]`, None).Replace("a b.c_d", ""); got != "abcd" {
		t.Errorf("replace %q", got)
	}
}

// Security finding 14: catastrophic backtracking is cut off by MaxSteps
// (no match, logged once per pattern) instead of spending the CPU budget.
func TestStepBudget(t *testing.T) {
	var logged []string
	old := BudgetExceeded
	BudgetExceeded = func(p string, n int) { logged = append(logged, p) }
	t.Cleanup(func() { BudgetExceeded = old })
	re := MustCompile(`^(a+)+$`, None)
	in := strings.Repeat("a", 40) + "b"
	start := time.Now()
	if re.IsMatch(in) {
		t.Fatal("matched")
	}
	if re.IsMatch(in) {
		t.Fatal("matched")
	}
	if d := time.Since(start); d > 5*time.Second {
		t.Fatalf("took %v", d)
	}
	if len(logged) != 1 {
		t.Fatalf("logged %d times", len(logged))
	}
	// Ordinary inputs are unaffected.
	if !re.IsMatch("aaa") {
		t.Fatal("aaa")
	}
}
