package analysis_test

import "testing"

// TestGuardedSubstringReturns covers the substring views a guarded string
// result may take: one view beside other results, views on separate paths, an
// aliased parameter, a field behind an eligible receiver, nested and
// parenthesized views, omitted bounds, and the len or cap assumptions a bound
// alone carries, including deduplication across bounds and views.
func TestGuardedSubstringReturns(t *testing.T) {
	for _, tc := range []struct {
		name, function, src, want string
		assumptions               int
	}{
		{"split", "Split", decl(
			`func Split(s string, at int) (string, string, bool) { if at < 0 || at > len(s) { return s, "", false }; return s[:at], s[at:], true }`,
		), conditionalBound, 1},
		{"one substring", "Head", decl(
			`func Head(s string) string { if s == "" { return "none" }; return s[:1] }`,
		), establishedBound, 0},
		{"omitted bounds", "Whole", decl(
			`func Whole(s string) string { if s == "" { return "none" }; return s[:] }`,
		), establishedBound, 0},
		{"views on both paths", "Cut", decl(
			`func Cut(s string, a, b int) (string, string) { if a > b { return s[:a], "" }; return "", s[b:] }`,
		), establishedBound, 0},
		{"aliased parameter", "View", decl("type Text = string",
			`func View(s Text) (string, bool) { if s == "" { return "", false }; return s[1:], true }`,
		), establishedBound, 0},
		{"field behind a receiver", "View", decl("type Box struct{ Tag string }",
			`func (b *Box) View() (string, bool) { if b.Tag == "" { return "", false }; return b.Tag[1:], true }`,
		), establishedBound, 0},
		{"nested view", "Inner", decl(
			`func Inner(s string, a, b int) (string, bool) { if a > b { return "", false }; return s[a:b][0:1], true }`,
		), establishedBound, 0},
		{"parenthesized view", "Paren", decl(
			`func Paren(s string) (string, bool) { if s == "" { return "", false }; return (s[:]), true }`,
		), establishedBound, 0},
		{"length bound", "Trim", decl(
			`func Trim(s string, ok bool) (string, bool) { if !ok { return "", false }; return s[len(s)-1:], true }`,
		), conditionalBound, 1},
		{"capacity bound", "Tail", decl(
			`func Tail(s string, buf []byte, ok bool) (string, bool) { if !ok { return "", false }; return s[:cap(buf)], true }`,
		), conditionalBound, 1},
		{"merged bounds", "Ends", decl(
			`func Ends(s string, ok bool) (string, bool) { if !ok { return "", false }; return s[len(s)-1:len(s)], true }`,
		), conditionalBound, 1},
		{"length and capacity bounds", "Both", decl(
			`func Both(s string, buf []byte, ok bool) (string, bool) { if !ok { return "", false }; return s[len(s)-cap(buf):], true }`,
		), conditionalBound, 2},
		{"nested bound", "Inner", decl(
			`func Inner(s string, ok bool) (string, bool) { if !ok || s == "" { return "", false }; return s[:len(s)][1:], true }`,
		), conditionalBound, 1},
		{"two views merge one bound", "Pair", decl(
			`func Pair(s string, ok bool) (string, string) { if !ok { return "", "" }; return s[len(s)-1:], s[:len(s)] }`,
		), conditionalBound, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			checkGuardReturn(t, tc.src, tc.function, tc.want, tc.assumptions)
		})
	}
}

// TestGuardedSubstringReturnsRefusals covers the views the rule turns away.
// Each keeps the guard and the signature the rule admits, and the refused part
// is the view itself: a base that is not existing storage, a bound the rules
// cannot cost, an expression that is not a bare view, or a result spelling the
// rule never admitted.
func TestGuardedSubstringReturnsRefusals(t *testing.T) {
	for _, tc := range []struct{ name, function, src string }{
		{"a call base", "View", decl(
			"func rest(s string) string { return s }",
			`func View(s string) (string, bool) { if s == "" { return "", false }; return rest(s)[1:], true }`,
		)},
		{"a conversion", "Wrap", decl(
			`func Wrap(s string) (string, bool) { if s == "" { return "", false }; return string(s[1:]), true }`,
		)},
		{"concatenation", "Join", decl(
			`func Join(s string) (string, bool) { if s == "" { return "", false }; return s[1:] + s, true }`,
		)},
		{"an unknown bound", "View", decl("var work func() int",
			`func View(s string) (string, bool) { if s == "" { return "", false }; return s[work():], true }`,
		)},
		{"an unknown inner bound", "View", decl("var work func() int",
			`func View(s string) (string, bool) { if s == "" { return "", false }; return s[work():][:1], true }`,
		)},
		{"an indexed base", "View", decl(
			`func View(rows []string, i int) (string, bool) { if len(rows) == 0 { return "", false }; return rows[i][1:], true }`,
		)},
		{"an aliased result", "View", decl("type Text = string",
			`func View(s string) (Text, bool) { if s == "" { return "", false }; return s[1:], true }`,
		)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			checkGuardRefusal(t, tc.src, tc.function)
		})
	}
}

// TestGuardedSubstringReturnsIllTyped covers the malformed view.
func TestGuardedSubstringReturnsIllTyped(t *testing.T) {
	src := decl(`func Bad(s string) (string, bool) { if s == "" { return "", false }; return s[0:1:1], true }`)
	checkGuardIllTyped(t, src, "Bad")
}

// TestGuardedSubstringMixedReadsAndViews checks a declaration whose string
// results mix an indexed read with a view. Both clauses reach the proof, and
// neither claims more than the shape costs.
func TestGuardedSubstringMixedReadsAndViews(t *testing.T) {
	src := decl(`func Mix(xs []string, s string, i int) (string, string, bool) { if len(xs) == 0 || i >= len(s) { return "", "", false }; return xs[i], s[i:], true }`)
	report, _ := analyzeSource(t, src)
	if report.IllTyped {
		t.Fatalf("unexpected type errors: %v", report.TypeErrors)
	}
	checkGuardResult(t, report, "Mix", conditionalBound, 1)
	checkGuardProof(t, src, "Mix",
		[]string{"index", "bounds check", "constant work per explicit bound", "sharing the bytes"},
		[]string{"in range", "in bounds", "allocat"})
}

// TestGuardedSubstringEvidence checks what the proof says. A view names the
// constant work per bound and the shared bytes, and claims no safety and no
// storage. A declaration without a view keeps the explanation it had.
func TestGuardedSubstringEvidence(t *testing.T) {
	for _, tc := range []struct {
		name, src, function string
		required, forbidden []string
	}{
		{
			"a view",
			decl(`func View(s string) (string, bool) { if s == "" { return "", false }; return s[1:], true }`),
			"View",
			[]string{"constant work per explicit bound", "sharing the bytes", "fixed-size descriptor"},
			[]string{"in range", "in bounds", "valid bound", "allocat", "bounds check"},
		},
		{
			"no view",
			decl(`func Present(s string) (string, bool) { if s == "" { return "", false }; return s, true }`),
			"Present",
			[]string{"fixed-size descriptor"},
			[]string{"substring", "bounds check"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			checkGuardProof(t, tc.src, tc.function, tc.required, tc.forbidden)
		})
	}
}

// TestGuardedSubstringKeepsScope holds the line the declaration proof must not
// move: the guard and the returns keep the standalone results the ordinary
// rules give them, and only the declaration covers the views.
func TestGuardedSubstringKeepsScope(t *testing.T) {
	src := decl(`func Split(s string, at int) (string, string, bool) { if at < 0 || at > len(s) { return s, "", false }; return s[:at], s[at:], true }`)
	checkGuardScope(t, src, "Split", conditionalBound, "if at < 0", `return s, "", false`, "return s[:at], s[at:], true")
}
