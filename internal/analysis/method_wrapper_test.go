package analysis_test

import (
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/analysis"
	"github.com/hirebrianm/gobigo/internal/source"
	"github.com/hirebrianm/gobigo/internal/syntax"
)

// conversionShadow is the one precondition the wrapper bound carries: the same
// assumption the string conversion rule states.
const conversionShadow = "no unchecked source shadows the predeclared type string"

// wrapperReason is the declaration clause the wrapper rule states, and what the
// package test reads to find the result it is about.
const wrapperReason = "forwards the receiver to one direct conversion method"

// wrapperPair is the representative example, and the shape it earns comes from the
// BurntSushi toml receiver it reproduces. Label is a defined string value type;
// convert is the direct conversion the string conversion rule proves, and Wrapped
// forwards its own receiver to it and nothing else. The same pair over a second
// type holds the two Wrapped methods apart.
const wrapperPair = `package demo

type Label string
type Other string

func (l Label) convert() string { return string(l) }
func (l Label) Wrapped() string { return l.convert() }

func (o Other) convert() string { return string(o) }
func (o Other) Wrapped() string { return o.convert() }
`

// TestDirectMethodWrapperIsConditional covers the supported shape in all three
// scopes the rule records and over two types at once.
//
// Reasoning: the checker binds l.convert to the Label.convert method object and
// the receiver l is that method's own receiver by object identity, and the callee
// is one direct conversion of its own receiver, which the rules already charge a
// constant to. One invocation therefore performs one verified conversion, copies
// one fixed-size descriptor into the call and one back out, so the whole
// declaration is Θ(1) whatever the receiver's length, the empty one included. The
// bound is conditional on string referring to the predeclared type, exactly as the
// conversion it forwards to is.
func TestDirectMethodWrapperIsConditional(t *testing.T) {
	report, _ := analyzeSource(t, wrapperPair)
	if report.IllTyped {
		t.Fatalf("fixture is ill typed: %v", report.TypeErrors)
	}
	if got := describeBound(declarationOf(t, report, "Wrapped")); got != conditionalBound {
		t.Errorf("func Wrapped is %s, want %s\n  reason: %s", got, conditionalBound,
			declarationOf(t, report, "Wrapped").Reason)
	}
	// The callee keeps the bound it already carried: the rule proves a caller and
	// changes no callee.
	for _, result := range report.Results {
		if result.Kind == analysis.TargetFunction && result.Name == "convert" &&
			describeBound(result) != conditionalBound {
			t.Errorf("the callee convert is %s, want %s", describeBound(result), conditionalBound)
		}
	}
	// The declaration, its sole return and the call each carry the same claim over
	// the same single assumption, and none of them states any other fact.
	for _, target := range []struct {
		anchor string
		kind   analysis.TargetKind
	}{
		{"func (l Label) Wrapped", analysis.TargetFunction},
		{"return l.convert()", analysis.TargetStatement},
		{"l.convert()", analysis.TargetExpression},
		{"func (o Other) Wrapped", analysis.TargetFunction},
		{"return o.convert()", analysis.TargetStatement},
		{"o.convert()", analysis.TargetExpression},
	} {
		result := onlyResultAt(t, report, wrapperPair, target.anchor, target.kind, "")
		bound := result.Time
		if describeBound(result) != conditionalBound || bound.Growth != analysis.GrowthConstant ||
			carriesAForeignFact(result) || len(bound.Assumptions) != 1 || bound.Assumptions[0] != conversionShadow {
			t.Fatalf("unexpected bound for %q:\n%s", target.anchor, dumpResults(report))
		}
		text := strings.Join(bound.Evidence, " ")
		if !strings.Contains(text, "verified conversion") || !strings.Contains(text, "fixed-size") {
			t.Errorf("missing wrapper evidence for %q: %q", target.anchor, text)
		}
	}
	// Each target of one wrapper states its own claim, so no reason, evidence slice
	// or assumption slice is shared between them.
	reasons, evidence, assumptions := map[string]bool{}, map[*string]bool{}, map[*string]bool{}
	for _, anchor := range []string{"func (l Label) Wrapped", "return l.convert()", "l.convert()"} {
		result := onlyResultAt(t, report, wrapperPair, anchor, kindOf(wrapperPair, anchor), "")
		if result.Reason == "" || reasons[result.Reason] || evidence[&result.Time.Evidence[0]] ||
			assumptions[&result.Time.Assumptions[0]] {
			t.Errorf("scope or mutable proof data shared at %q", anchor)
		}
		reasons[result.Reason] = true
		evidence[&result.Time.Evidence[0]] = true
		assumptions[&result.Time.Assumptions[0]] = true
	}
}

// kindOf names the kind one wrapper anchor reports, so a fixture spells its three
// targets without repeating the kind at each.
func kindOf(src, anchor string) analysis.TargetKind {
	switch {
	case strings.HasPrefix(anchor, "func "):
		return analysis.TargetFunction
	case strings.HasPrefix(anchor, "return "):
		return analysis.TargetStatement
	default:
		return analysis.TargetExpression
	}
}

// TestDirectMethodWrapperRefusals holds the near misses the checker accepts. Every
// row keeps its own declaration unknown.
//
// Reasoning: the rule admits one call of one method of the caller's own receiver
// type over a callee the conversion rule proves. A second statement, a named
// result, another type's method, a promoted, pointer or interface selection, an
// argument, a free function, a wrapper of a wrapper and a cycle each break one of
// those, so no callee is proved and the caller keeps the bound the ordinary rules
// give it.
//
// The fixture holds no declaration the checker rejects, so the table asserts the
// fixture is well typed and the refusal is the caller's shape alone. The rows that
// need a fixture of their own live in TestDirectMethodWrapperRefusalsOnTheirOwn.
func TestDirectMethodWrapperRefusals(t *testing.T) {
	for _, tc := range []struct{ name, function string }{
		{"a second statement", "func (l Label) Two() string { x := l.convert(); return x }"},
		{"a named result", "func (l Label) Named() (out string) { return l.convert() }"},
		{`another type's method`, `func (l Label) ViaOther() string { return Other("x").convert() }`},
		{"a promoted receiver", "func (o Outer) Wrapped() string { return o.convert() }"},
		{"an interface selection", "func (l Label) ViaIface() string { return Doer(l).Wrapped() }"},
		{"an argument", "func (l Label) Args() string { return l.extra(1) }"},
		{"a free function", "func (l Label) ViaFree() string { return convertText(l) }"},
		{"a wrapper of a wrapper", "func (l Label) Third() string { return l.Second() }"},
		{"a pointer receiver", "func (l *Label) Ptr() string { return l.Pointer() }"},
		{"a generic receiver", "func (g Generic[T]) Wrapped() string { return g.convert() }"},
		{"a cycle", "func (l Label) Loop() string { return l.Loop() }"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := decl("type Label string", "type Other string", "type Outer struct{ Label }",
				"type Doer interface{ Wrapped() string }", "type Generic[T any] string",
				"func convertText(v Label) string { return string(v) }",
				"func (l Label) convert() string { return string(l) }",
				"func (l Label) Wrapped() string { return l.convert() }",
				"func (l Label) Second() string { return l.convert() }",
				"func (o Other) convert() string { return string(o) }",
				"func (g Generic[T]) convert() string { return string(g) }",
				"func (l *Label) Pointer() string { return string(*l) }",
				"func (l Label) extra(i int) string { return string(l) }",
				tc.function)
			report, _ := analyzeSource(t, src)
			if report.IllTyped {
				t.Fatalf("fixture is ill typed: %v", report.TypeErrors)
			}
			// The anchor names the caller itself: two rows declare Wrapped on a type
			// of their own, so the name alone would not say which declaration it read.
			got := onlyResultAt(t, report, src, tc.function, analysis.TargetFunction, "")
			if got.Time.Supported() {
				t.Errorf("claimed as %s, want unknown\n  reason: %s", describeBound(got), got.Reason)
			}
		})
	}
}

// TestDirectMethodWrapperRefusalsOnTheirOwn holds the near misses that cannot share
// the well-typed fixture: the caller over a type the checker rejected, a caller
// whose receiver type declares no helper method of its own at all, so no sibling
// conversion stands beside it, and a caller whose helper the source never declares.
// Each row states the source it needs and whether the checker must accept it.
func TestDirectMethodWrapperRefusalsOnTheirOwn(t *testing.T) {
	for _, tc := range []struct {
		name, caller, source string
		illTyped             bool
	}{
		{"a rejected type name", "func (b Broken) Wrapped() string { return b.convert() }",
			decl("type Broken string", "type Broken int",
				"func (b Broken) convert() string { return string(b) }",
				"func (b Broken) Wrapped() string { return b.convert() }"), true},
		{"a caller with no helper of its own", "func (s Solo) ViaFree() string { return soloText(s) }",
			decl("type Solo string", "func soloText(v Solo) string { return string(v) }",
				"func (s Solo) ViaFree() string { return soloText(s) }"), false},
		{"a caller whose helper the source never declares", "func (l Label) Wrapped() string { return l.convert() }",
			decl("type Label string", "func (l Label) Wrapped() string { return l.convert() }"), true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			report, _ := analyzeSource(t, tc.source)
			if report.IllTyped != tc.illTyped {
				t.Fatalf("fixture is ill typed = %v, want %v: %v", report.IllTyped, tc.illTyped,
					report.TypeErrors)
			}
			got := onlyResultAt(t, report, tc.source, tc.caller, analysis.TargetFunction, "")
			if got.Time.Supported() {
				t.Errorf("claimed as %s, want unknown\n  reason: %s", describeBound(got), got.Reason)
			}
		})
	}
}

// TestDirectMethodWrapperRefusesAnAliasReceiver holds the alias the checker erases:
// go/types resolves a receiver the source spells through an alias to the type it
// aliases, so the receiver the signature reports says nothing about the spelling
// the source holds. Both sides of the hop read the declared receiver syntax, so
// neither a wrapper over an alias nor a call of a conversion an alias declares over
// the type it aliases is proved, and the blank method the checker refuses to resolve
// names nothing to forward to.
//
// Reasoning: Alias is an alias of Text, so ViaAlias forwards over a type the source
// never declared a receiver for and AliasTarget forwards to a conversion the alias
// declares; a blank method name is not a method any source can select, and the
// checker accepts several blank declarations of one name without reporting any. The
// two conversions keep the bound the conversion rule already gives them: gating the
// callee changes no callee.
func TestDirectMethodWrapperRefusesAnAliasReceiver(t *testing.T) {
	const src = `package demo

type Text string
type Alias = Text

func (x Text) cast() string { return string(x) }
func (x Alias) ViaAlias() string { return x.cast() }
func (x Alias) aliased() string { return string(x) }
func (x Text) AliasTarget() string { return x.aliased() }
func (x Text) _() string { return x.cast() }
`
	report, _ := analyzeSource(t, src)
	if report.IllTyped {
		t.Fatalf("fixture is ill typed: %v", report.TypeErrors)
	}
	for _, name := range []string{"ViaAlias", "AliasTarget", "_"} {
		if got := declarationOf(t, report, name); got.Time.Supported() {
			t.Errorf("func %s is claimed as %s, want unknown\n  reason: %s", name, describeBound(got), got.Reason)
		}
	}
	for _, name := range []string{"cast", "aliased"} {
		if got := declarationOf(t, report, name); describeBound(got) != conditionalBound {
			t.Errorf("func %s is %s, want %s\n  reason: %s", name, describeBound(got), conditionalBound, got.Reason)
		}
	}
}

// TestDirectMethodWrapperRefusesADuplicateMethod holds the name the source declares
// twice over. The checker reports a redeclared method at its second declaration
// only, so the first keeps a usable object and diagnostics of its own and no
// per-declaration read sees the pair. The rule therefore reads the slot the checker
// holds for the receiver type and the method name, and neither copy of a wrapper
// forwards a receiver, whichever file holds the other.
//
// Reasoning: a slot is keyed by the receiver type the checker holds and the method
// name, so a same-named method of another type holds a slot of its own and keeps the
// bound it already carried, and the conversion the duplicates forward to keeps the
// one the conversion rule gives it.
func TestDirectMethodWrapperRefusesADuplicateMethod(t *testing.T) {
	const helper = "func (x Text) cast() string { return string(x) }"
	const wrapper = "func (x Text) Show() string { return x.cast() }"
	const sibling = "type Other string\n\nfunc (o Other) convert() string { return string(o) }\n" +
		"func (o Other) Kept() string { return o.convert() }"

	t.Run("one file", func(t *testing.T) {
		src := decl("type Text string", helper, wrapper, wrapper, sibling)
		report, _ := analyzeSource(t, src)
		if !report.IllTyped {
			t.Fatalf("the checker must reject the duplicate declaration: %s", src)
		}
		wantDuplicateWrapperRefused(t, report.Results)
	})

	for _, layout := range []struct {
		name      string
		selection []source.Snapshot
	}{
		{"two files, first copy first", []source.Snapshot{
			packageInput("helper.go", "type Text string\n\n"+helper),
			packageInput("a.go", wrapper),
			packageInput("b.go", wrapper+"\n\n"+sibling)}},
		{"two files, first copy last", []source.Snapshot{
			packageInput("helper.go", "type Text string\n\n"+helper+"\n\n"+sibling),
			packageInput("a.go", wrapper),
			packageInput("b.go", wrapper)}},
	} {
		t.Run(layout.name, func(t *testing.T) {
			files, set := syntax.DiscoverTogether(layout.selection)
			var results []analysis.Result
			for _, report := range packageReports(t, files, set) {
				results = append(results, report.Results...)
			}
			wantDuplicateWrapperRefused(t, results)
		})
	}
}

// wantDuplicateWrapperRefused asserts that both copies of the wrapper keep their own
// unknown bound, and that the conversion they forward to and the healthy sibling
// method of another type each keep the one bound they already carried.
func wantDuplicateWrapperRefused(t *testing.T, results []analysis.Result) {
	t.Helper()
	counts := map[string]int{}
	for _, result := range results {
		if result.Kind != analysis.TargetFunction {
			continue
		}
		if result.Name != "Show" && result.Name != "cast" && result.Name != "Kept" {
			continue
		}
		counts[result.Name]++
		want := conditionalBound
		if result.Name == "Show" {
			want = "unknown"
		}
		if got := describeBound(result); got != want {
			t.Errorf("func %s is %s, want %s\n  reason: %s", result.Name, got, want, result.Reason)
		}
	}
	if counts["Show"] != 2 || counts["cast"] != 1 || counts["Kept"] != 1 {
		t.Errorf("the selection holds %d Show, %d cast and %d Kept declarations, want 2, 1 and 1",
			counts["Show"], counts["cast"], counts["Kept"])
	}
}

// TestDirectMethodWrapperRefusesAPointerAliasSlot holds the slot a pointer alias
// spells. The checker erases the alias, so a receiver the source writes as an
// alias of *Text claims the same slot as a value receiver of Text, and the pair
// spoils it for good: neither copy forwards and a third claimant cannot restore
// the slot. Good is the healthy sibling over a type of its own.
//
// Reasoning: Text.cast and the aliased pointer declaration declare one method
// name over one receiver type the checker holds, so the slot answers to no single
// method and Text.Show stays unknown even though a third claimant declares the
// name once more, while Good.Peek forwards to one proved conversion over a slot of
// its own.
//
// A third claimant is an ordinary duplicate that refuses the caller on its own, so
// the second row drops it and keeps only the value receiver and the alias: two
// declarations, one over the pointer alias, still spoil the slot, and that row is
// what tells the alias apart from a collision any duplicate would cause.
func TestDirectMethodWrapperRefusesAPointerAliasSlot(t *testing.T) {
	const thirdClaimant = "func (x Text) cast() string { return \"third\" }\n"
	const src = `package demo

type Text string
type Ptr = *Text

func (x Text) cast() string { return string(x) }
func (x Ptr) cast() string { return "other" }
func (x Text) cast() string { return "third" }
func (x Text) Show() string { return x.cast() }

type Good string

func (x Good) cast() string { return string(x) }
func (x Good) Peek() string { return x.cast() }
`
	for _, tc := range []struct{ name, source string }{
		{"a third claimant", src},
		{"the alias pair alone", strings.Replace(src, thirdClaimant, "", 1)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			report, _ := analyzeSource(t, tc.source)
			if !report.IllTyped {
				t.Fatalf("the checker must reject the duplicate declaration: %s", tc.source)
			}
			if got := declarationOf(t, report, "Show"); got.Time.Supported() {
				t.Errorf("func Show is claimed as %s, want unknown\n  reason: %s", describeBound(got), got.Reason)
			}
			if got := declarationOf(t, report, "Peek"); describeBound(got) != conditionalBound {
				t.Errorf("func Peek is %s, want %s\n  reason: %s", describeBound(got), conditionalBound, got.Reason)
			}
		})
	}
}

// TestDirectMethodWrapperRefusesADuplicateCallee holds the duplicate on the callee
// side. A checker that picks the first method of a name the source declares twice
// over cannot establish that the name stands for one method at all, so a duplicate
// callee makes the wrapper unknown exactly as a duplicate wrapper does, whichever
// copy the call resolves to and whatever order the files came in.
//
// Reasoning: Text declares cast twice over one value receiver and Other declares
// it once over a value and once over a pointer receiver, so each pair claims one
// slot and neither name answers to one method. Good is the same-named healthy
// sibling: it declares the pair once, so its wrapper forwards to one proved
// conversion and keeps the bound it already carried. Each cast of a contested pair
// keeps the shared identity refusal — the checker reports a redeclared method at
// its second declaration only, so a proof over the first copy would claim a
// method no call can rely on — the one healthy cast keeps the bound its own
// declaration earns, and the report says the source is ill typed.
func TestDirectMethodWrapperRefusesADuplicateCallee(t *testing.T) {
	const declarations = "type Text string\n\nfunc (x Text) cast() string { return string(x) }\n" +
		`func (x Text) cast() string { return "no" }` +
		"\n\ntype Other string\n\nfunc (x Other) cast() string { return string(x) }\n" +
		`func (x *Other) cast() string { return "no" }`
	const healthy = "type Good string\n\nfunc (r Good) cast() string { return string(r) }"
	const wrappers = "func (x Text) Show() string { return x.cast() }\n" +
		"func (x Other) Show() string { return x.cast() }\n" +
		"func (r Good) Show() string { return r.cast() }"
	// The two duplicate copies a third file holds, so the wrapper file sees neither
	// of them and the pair only meets in the selection.
	const apart = "func (x Text) cast() string { return \"no\" }\n\n" +
		`func (x *Other) cast() string { return "no" }`
	const firstCopies = "type Text string\n\nfunc (x Text) cast() string { return string(x) }\n" +
		"\n\ntype Other string\n\nfunc (x Other) cast() string { return string(x) }"

	for _, layout := range []struct {
		name      string
		selection []source.Snapshot
	}{
		{"one file", []source.Snapshot{
			packageInput("all.go", strings.Join([]string{declarations, healthy, wrappers}, "\n\n"))}},
		{"declarations first", []source.Snapshot{
			packageInput("decls.go", strings.Join([]string{declarations, healthy}, "\n\n")),
			packageInput("wrappers.go", wrappers)}},
		{"wrappers first", []source.Snapshot{
			packageInput("wrappers.go", wrappers),
			packageInput("decls.go", strings.Join([]string{declarations, healthy}, "\n\n"))}},
		{"duplicate copies apart", []source.Snapshot{
			packageInput("decls.go", strings.Join([]string{firstCopies, healthy}, "\n\n")),
			packageInput("again.go", apart),
			packageInput("wrappers.go", wrappers)}},
	} {
		t.Run(layout.name, func(t *testing.T) {
			files, set := syntax.DiscoverTogether(layout.selection)
			reports := packageReports(t, files, set)
			illTyped := false
			for _, report := range reports {
				illTyped = illTyped || report.IllTyped
			}
			if !illTyped {
				t.Fatalf("the checker must reject the duplicate declarations: %s", layout.name)
			}
			wantDuplicateCalleeRefused(t, reports)
		})
	}
}

// wantDuplicateCalleeRefused asserts that the wrapper over a duplicated callee stays
// unknown on both conflicting types while the same-named healthy sibling stays
// conditional, that each cast of a contested pair keeps the shared identity
// refusal, and that the one healthy cast keeps the bound the conversion rule gives
// it. Every layout holds the three wrappers in one file in this order, and the
// declaration results of one file keep source order, so the list names the type it
// belongs to.
func wantDuplicateCalleeRefused(t *testing.T, reports []analysis.Report) {
	t.Helper()
	var wrappers, casts []analysis.Result
	for _, report := range reports {
		for _, result := range report.Results {
			if result.Kind != analysis.TargetFunction {
				continue
			}
			switch result.Name {
			case "Show":
				wrappers = append(wrappers, result)
			case "cast":
				casts = append(casts, result)
			}
		}
	}
	if len(wrappers) != 3 || len(casts) != 5 {
		t.Fatalf("the selection holds %d Show and %d cast declarations, want 3 and 5",
			len(wrappers), len(casts))
	}
	for index, want := range []string{"unknown", "unknown", conditionalBound} {
		if got := describeBound(wrappers[index]); got != want {
			t.Errorf("func Show over the %s type is %s, want %s\n  reason: %s",
				[]string{"first", "second", "third"}[index], got, want, wrappers[index].Reason)
		}
	}
	// The rule claims no callee: no cast carries the wrapper's claim, the four
	// claimants of the two contested pairs keep the shared identity refusal at an
	// unknown bound, and the one cast the source declares once keeps the bound the
	// conversion rule gives it.
	claimed, contested := 0, 0
	for _, cast := range casts {
		if strings.Contains(cast.Reason, wrapperReason) {
			claimed++
		}
		if strings.Contains(cast.Reason, contestedIdentity) {
			contested++
			if cast.Time.Supported() {
				t.Errorf("a contested cast is claimed as %s, want unknown\n  reason: %s",
					describeBound(cast), cast.Reason)
			}
		} else if got := describeBound(cast); got != conditionalBound {
			t.Errorf("the healthy cast is %s, want %s\n  reason: %s", got, conditionalBound, cast.Reason)
		}
	}
	if claimed != 0 {
		t.Errorf("the wrapper rule claims %d of the five casts, want 0", claimed)
	}
	if contested != 4 {
		t.Errorf("the identity refusal claims %d of the five casts, want 4", contested)
	}
}

// TestDirectMethodWrapperShadowedString holds the shadow the conversion bound is
// conditional on: a local type declaration that reuses the predeclared name leaves
// the receiver a different type, so neither the callee nor the wrapper is proved.
func TestDirectMethodWrapperShadowedString(t *testing.T) {
	src := decl("type string = []byte", "type Label string",
		"func (l Label) convert() string { return string(l) }",
		"func (l Label) Wrapped() string { return l.convert() }")
	report, _ := analyzeSource(t, src)
	if report.IllTyped {
		t.Fatalf("fixture is ill typed: %v", report.TypeErrors)
	}
	for _, name := range []string{"convert", "Wrapped"} {
		if got := declarationOf(t, report, name); got.Time.Supported() {
			t.Errorf("func %s is claimed as %s, want unknown\n  reason: %s", name, describeBound(got), got.Reason)
		}
	}
}

// TestPackageDirectMethodWrapperAcrossFiles covers the wrapper across a package
// selection: the callee resolves in one file and in both two-file orders, and the
// evidence states the package scope the selection earns.
func TestPackageDirectMethodWrapperAcrossFiles(t *testing.T) {
	const callee = `type Label string

func (l Label) convert() string { return string(l) }`
	const caller = "func (l Label) Wrapped() string { return l.convert() }"
	for _, layout := range []struct {
		name      string
		selection []source.Snapshot
	}{
		{"one file", []source.Snapshot{packageInput("only.go", callee+"\n"+caller)}},
		{"two files, callee first", []source.Snapshot{
			packageInput("callee.go", callee), packageInput("caller.go", caller)}},
		{"two files, caller first", []source.Snapshot{
			packageInput("caller.go", caller), packageInput("callee.go", callee)}},
	} {
		t.Run(layout.name, func(t *testing.T) {
			files, set := syntax.DiscoverTogether(layout.selection)
			var found analysis.Result
			for _, report := range packageReports(t, files, set) {
				for _, result := range report.Results {
					if strings.Contains(result.Reason, wrapperReason) {
						found = result
					}
				}
			}
			if got := describeBound(found); got != conditionalBound {
				t.Errorf("the wrapper is %s, want %s\n  reason: %s", got, conditionalBound, found.Reason)
			}
			if !containsEvidence(found.Time.Evidence, "a method object the package declares as Label.convert") {
				t.Errorf("the evidence lacks the package scope: %v", found.Time.Evidence)
			}
		})
	}
}

// TestDirectMethodWrapperIsolationHolds the boundary the two refusals share: a
// caller whose conversion callee the rules cannot prove — an unproved sibling, or
// a helper the source changed away from the direct conversion — keeps its own
// declaration unknown, while the callee keeps whatever bound it still earns.
func TestDirectMethodWrapperIsolationHolds(t *testing.T) {
	const caller = "func (l Label) Wrapped() string { return l.convert() }"
	for _, tc := range []struct{ name, callee string }{
		{"an unproved sibling", "type Label string\n\nfunc (l Label) convert() string { return wrong }"},
		{"a changed helper", `type Label string

func (l Label) convert() string { return string(l) + "!" }`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			report, _ := analyzeSource(t, decl(tc.callee, caller))
			if got := declarationOf(t, report, "Wrapped"); got.Time.Supported() {
				t.Errorf("claimed as %s, want unknown\n  reason: %s", describeBound(got), got.Reason)
			}
			for _, result := range report.Results {
				if strings.Contains(result.Reason, wrapperReason) {
					t.Errorf("the wrapper is claimed as %s at line %d", describeBound(result),
						result.Target.Range.Start.Line)
				}
			}
		})
	}
}
