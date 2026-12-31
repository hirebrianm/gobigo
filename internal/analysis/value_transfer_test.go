package analysis_test

import (
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/analysis"
	"github.com/hirebrianm/gobigo/internal/source"
	"github.com/hirebrianm/gobigo/internal/syntax"
)

// The facts the value transfer record states: one frame fact and one
// returned-form fact per shape. The record proves two constant measures and
// nothing about allocation, safety, retention, concurrency, physical bytes, the
// stack or a total.
const (
	transferFrameFact   = "one logical call frame holding the one parameter and the bounded temporaries of the return, excluding the inputs and the result"
	transferStructFact  = "the one fixed-size struct value copied into the result over its declared fields, traversing none of the data those fields refer to"
	transferPointerFact = "the one fixed-size pointer copied into the result, while the storage the pointer names stays shared and is not copied"
	transferSliceFact   = "the one slice descriptor copied into the result, while the backing array the descriptor names stays shared and is not copied"
)

// transferForbidden holds the words a value transfer record never uses: the
// record claims no allocation, no cumulative or total measure and no lifetime
// fact beyond the shared storage the copy leaves in place.
var transferForbidden = []string{"allocat", "safe", "retain", "concurren", "physical", "stack", "total", "cumulative", "nil"}

// The two facts the slice field getter record states: the getter frame and the
// one copied slice descriptor, whose backing array stays shared input storage.
const (
	sliceGetterFrameFact = "one logical call frame holding the pointer receiver and the bounded " +
		"temporaries of the field read, excluding the inputs and the result"
	sliceGetterFact = "the one slice descriptor copied into the result, while the field's " +
		"existing backing array stays shared and is not copied"
)

// wantTransferRecord asserts the record one supported transfer states: two
// constant measures over one invocation, the frame fact and the one returned-
// form fact, and no measure or word the record does not prove.
func wantTransferRecord(t *testing.T, report analysis.Report, result analysis.Result, want string) {
	t.Helper()
	wantSpaceRecord(t, report, result, transferFrameFact, want)
}

// wantSliceGetterRecord asserts the record one supported slice field getter
// states, which carries the getter's own frame fact beside the descriptor form.
func wantSliceGetterRecord(t *testing.T, report analysis.Report, result analysis.Result) {
	t.Helper()
	wantSpaceRecord(t, report, result, sliceGetterFrameFact, sliceGetterFact)
}

// wantSpaceRecord is the shared check: two constant measures over one
// invocation, the named frame and returned-form facts, and no measure or word
// the record does not prove.
func wantSpaceRecord(t *testing.T, report analysis.Report, result analysis.Result, frame, want string) {
	t.Helper()
	space := result.Space
	if space == nil {
		t.Fatalf("%s states no space:\n%s", result.Name, dumpResults(report))
	}
	if !space.Supported() {
		t.Errorf("%s: the record is not supported", result.Name)
	}
	if space.Scope != analysis.SpaceScope {
		t.Errorf("%s: scope = %q, want %q", result.Name, space.Scope, analysis.SpaceScope)
	}
	if space.Total != nil || space.Stack != nil || space.CumulativeAllocation != nil {
		t.Errorf("%s: the record claims a measure it does not prove: %+v", result.Name, space)
	}
	wantMeasure(t, "additional space", space.Additional)
	wantMeasure(t, "output space", space.Output)
	joined := strings.Join(space.Evidence, " ")
	if !strings.Contains(joined, frame) {
		t.Errorf("%s: the record lacks the frame fact:\n%s", result.Name, joined)
	}
	if !strings.Contains(joined, want) {
		t.Errorf("%s: the record lacks the returned form %q:\n%s", result.Name, want, joined)
	}
	for _, phrase := range transferForbidden {
		if strings.Contains(joined, phrase) {
			t.Errorf("%s: the record carries %q:\n%s", result.Name, phrase, joined)
		}
	}
	if len(space.Evidence) != 2 || len(space.Additional.Evidence) != 1 || len(space.Output.Evidence) != 1 ||
		space.Additional.Evidence[0] != space.Evidence[0] || space.Output.Evidence[0] != space.Evidence[1] {
		t.Errorf("%s: the record states its facts twice: %+v", result.Name, space)
	}
}

// TestValueTransferProvesFreeFunctions covers the three transfer forms: a
// fixed-cost struct value copied over its declared fields, a pointer whose
// target stays shared, and a slice whose backing array stays shared. Each
// declaration and its one return state the established Θ(1), and the declaration
// states the two constant measures beside it.
func TestValueTransferProvesFreeFunctions(t *testing.T) {
	const header = "type Desc struct{ a, b int }"
	for _, tt := range []struct{ name, declaration, function, want string }{
		{"struct value", "func CopyDesc(d Desc) Desc { return d }", "CopyDesc", transferStructFact},
		{"pointer", "func TransferDesc(d *Desc) *Desc { return d }", "TransferDesc", transferPointerFact},
		{"slice", "func Identity(d []int) []int { return d }", "Identity", transferSliceFact},
	} {
		t.Run(tt.name, func(t *testing.T) {
			src := decl(header, tt.declaration)
			report, _ := analyzeSource(t, src)
			if report.IllTyped {
				t.Fatalf("fixture is ill typed: %v", report.TypeErrors)
			}
			declaration := declarationOf(t, report, tt.function)
			if got := describeBound(declaration); got != establishedBound {
				t.Errorf("%s: bound = %s, want %s\n  reason: %s", tt.function, got, establishedBound, declaration.Reason)
			}
			wantTransferRecord(t, report, declaration, tt.want)
			// The proof lands on the declaration and its sole return, and the
			// return carries no storage measure of its own.
			closing := declarationAnchor(tt.declaration)
			statement := wantResult(t, report, src, analysis.TargetStatement, closing)
			if got := describeBound(statement); got != establishedBound {
				t.Errorf("%s: statement bound = %s, want %s\n  reason: %s", closing, got, establishedBound, statement.Reason)
			}
			wantNoCarriedFacts(t, statement)
		})
	}
}

// declarationAnchor reads the one return of a one-line declaration, so the
// statement anchor carries the declaration's own return statement.
func declarationAnchor(declaration string) string {
	body := declaration[strings.Index(declaration, "{ ")+2:]
	return strings.TrimSuffix(body, " }")
}

// TestValueTransferSoundAliases covers the aliases a transfer may carry: an
// alias of the slice type on both sides, a named slice type of the declaration's
// own package, and an alias result over a slice field. types.Identical erases a
// sound alias, so each form states the same record as the plain form.
func TestValueTransferSoundAliases(t *testing.T) {
	src := decl(
		"type Ints = []int",
		"type Names []string",
		"type Options struct{ tags []string }",
		"type Tags = []string",
		"func Aliased(d Ints) Ints { return d }",
		"func Named(d Names) Names { return d }",
		"func (o *Options) Tags() []string { return o.tags }",
		"func (o *Options) Tagged() Tags { return o.tags }",
	)
	report, _ := analyzeSource(t, src)
	if report.IllTyped {
		t.Fatalf("fixture is ill typed: %v", report.TypeErrors)
	}
	for _, tt := range []struct {
		name   string
		getter bool
	}{
		{"Aliased", false},
		{"Named", false},
		{"Tags", true},
		{"Tagged", true},
	} {
		declaration := declarationOf(t, report, tt.name)
		if got := describeBound(declaration); got != establishedBound {
			t.Errorf("%s: bound = %s, want %s\n  reason: %s", tt.name, got, establishedBound, declaration.Reason)
		}
		if tt.getter {
			wantSliceGetterRecord(t, report, declaration)
			continue
		}
		wantTransferRecord(t, report, declaration, transferSliceFact)
	}
}

// TestValueTransferEmptyAndAliasControls pins the two contrasts M34 opens with.
// A transfer of an empty input copies the one descriptor and traverses no
// element, so the record is the same at zero length and names no element count;
// the shared backing can remain live even at zero length. An alias control
// returns a slice that shares the input's backing array and retains that
// storage instead of allocating new storage, which the record words as the
// shared backing, while a declaration that constructs a result — the empty
// slice literal — states no transfer record at all.
func TestValueTransferEmptyAndAliasControls(t *testing.T) {
	src := decl(
		"func Echo(d []int) []int { return d }",
		"func Fresh() []int { return []int{} }",
	)
	report, _ := analyzeSource(t, src)
	if report.IllTyped {
		t.Fatalf("fixture is ill typed: %v", report.TypeErrors)
	}
	echo := declarationOf(t, report, "Echo")
	if got := describeBound(echo); got != establishedBound {
		t.Errorf("Echo: bound = %s, want %s\n  reason: %s", got, establishedBound, echo.Reason)
	}
	wantTransferRecord(t, report, echo, transferSliceFact)
	// The record names no element count: the two measures are constant over one
	// invocation whatever the input holds, including the empty input.
	if echo.Space.Additional.Dimension.Symbol != "" || echo.Space.Output.Dimension.Symbol != "" {
		t.Errorf("the transfer record states an input size: %+v", echo.Space)
	}
	// The construction states no transfer record.
	if fresh := declarationOf(t, report, "Fresh"); fresh.Space != nil {
		t.Errorf("the empty literal states the transfer record: %+v", fresh.Space)
	}
}

// TestValueTransferSpaceRefusals holds the near misses the storage rule must not
// cross. Each row states no transfer record: a clone, a wrong root, a mutation,
// an extra call, a generic, a variadic, a named result, a second parameter, a
// receiver and an unsupported field.
func TestValueTransferSpaceRefusals(t *testing.T) {
	const header = "type Desc struct{ a, b int }"
	const types = "type Nested struct{ inner Desc }\n\nvar shared []int\ntype Holder struct{ data []int }"
	for _, tt := range []struct{ name, declaration, function string }{
		{"clone", "func Clone(d []int) []int { return append([]int{}, d...) }", "Clone"},
		{"wrong root", "func Wrong(d []int) []int { return shared }", "Wrong"},
		{"extra call", "func Call(d []int) int { return len(d) }", "Call"},
		{"mutation", "func Mutate(d []int) []int { d = append(d, 1); return d }", "Mutate"},
		{"unsupported field", "func CopyNested(n Nested) Nested { return n }", "CopyNested"},
		{"generic", "func IdentityT[T any](d []T) []T { return d }", "IdentityT"},
		{"variadic", "func Vargs(d ...int) []int { return d }", "Vargs"},
		{"named result", "func NamedR(d []int) (out []int) { return out }", "NamedR"},
		{"second parameter", "func Two(d, e []int) []int { return d }", "Two"},
		{"receiver", "func (h *Holder) Get(d []int) []int { return d }", "Get"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			src := decl(header, types, tt.declaration)
			report, _ := analyzeSource(t, src)
			if report.IllTyped {
				t.Fatalf("fixture is ill typed: %v", report.TypeErrors)
			}
			if space := declarationOf(t, report, tt.function).Space; space != nil {
				t.Errorf("the refusal states storage: %+v\n%s", space, dumpResults(report))
			}
		})
	}
}

// TestValueTransferDuplicateNames refuses a name the source states twice over.
// The checker reports a duplicate free function at both declarations and a
// duplicate method at its second only, so neither copy of either pair is clean on
// its own: the getter owes the method slot the uniqueness the forwarding rules
// owe, so neither copy states a bound or storage whichever copy the checker
// resolves. The sound sibling keeps its proof.
func TestValueTransferDuplicateNames(t *testing.T) {
	const header = "type Desc struct{ a, b int }\n\ntype Holder struct{ data []int }"
	const duplicate = "func CopyDesc(d Desc) Desc { return d }"
	const getter = "func (h *Holder) Items() []int { return h.data }"
	src := decl(header, duplicate, duplicate, getter, getter,
		"func Sound(d Desc) Desc { return d }")
	report, _ := analyzeSource(t, src)
	if !report.IllTyped {
		t.Fatalf("the fixture should be ill typed: %v", report.TypeErrors)
	}
	copies := map[string]int{}
	for _, result := range report.Results {
		if result.Kind != analysis.TargetFunction {
			continue
		}
		switch result.Name {
		case "CopyDesc", "Items":
			copies[result.Name]++
			if result.Space != nil {
				t.Errorf("%s states space beside a duplicate: %+v", result.Name, result.Space)
			}
		}
	}
	if copies["CopyDesc"] != 2 || copies["Items"] != 2 {
		t.Fatalf("the report holds %d CopyDesc and %d Items results, want two of each:\n%s",
			copies["CopyDesc"], copies["Items"], dumpResults(report))
	}
	// The free pair states no bound at either copy: the checker reports the
	// duplicate at both declarations, so neither declaration is clean.
	for _, result := range report.Results {
		if result.Kind == analysis.TargetFunction && result.Name == "CopyDesc" &&
			describeBound(result) != boundUnknown {
			t.Errorf("CopyDesc copy: bound = %s, want %s\n  reason: %s",
				describeBound(result), boundUnknown, result.Reason)
		}
	}
	// The method pair states no bound at either copy either: the checker reports
	// the duplicate at its second copy only, so neither declaration is clean and
	// the getter owes the slot the uniqueness the forwarding rules owe.
	for _, result := range report.Results {
		if result.Kind != analysis.TargetFunction || result.Name != "Items" {
			continue
		}
		if got := describeBound(result); got != boundUnknown {
			t.Errorf("Items copy: bound = %s, want %s\n  reason: %s",
				got, boundUnknown, result.Reason)
		}
	}
	if got := describeBound(declarationOf(t, report, "Sound")); got != establishedBound {
		t.Errorf("Sound: bound = %s, want %s", got, establishedBound)
	}
	if declarationOf(t, report, "Sound").Space == nil {
		t.Errorf("Sound states no space beside the duplicates:\n%s", dumpResults(report))
	}
}

// TestValueTransferReceiverFaults holds the two receiver faults a direct slice
// getter's bound must not cross: a receiver declared over a name the checker
// reports twice, and a receiver over a struct spec the checker rejected. Each
// faulty getter states no bound and no storage, because a recovered type survives
// a rejected declaration, while the sound getter beside them keeps both.
func TestValueTransferReceiverFaults(t *testing.T) {
	for _, tt := range []struct {
		name, faulty, healthy string
		declarations          []string
	}{
		{
			"a receiver over a name stated twice", "Via", "Get",
			[]string{
				"type H struct{ data []int }",
				"type X = H",
				"type X = int",
				"func (h *X) Via() []int { return h.data }",
				"func (h *H) Get() []int { return h.data }",
			},
		},
		{
			"a receiver over a rejected struct spec", "Field", "Read",
			[]string{
				"type No struct{ Data []int; Data int }",
				"func (r *No) Field() []int { return r.Data }",
				"type Ok struct{ Data []int }",
				"func (o *Ok) Read() []int { return o.Data }",
			},
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			report, _ := analyzeSource(t, decl(tt.declarations...))
			if !report.IllTyped {
				t.Fatalf("the fixture should be ill typed: %v", report.TypeErrors)
			}
			declaration := declarationOf(t, report, tt.faulty)
			if got := describeBound(declaration); got != boundUnknown {
				t.Errorf("%s: bound = %s, want %s\n  reason: %s", tt.faulty, got, boundUnknown, declaration.Reason)
			}
			if declaration.Space != nil {
				t.Errorf("%s states storage beside its faulty receiver:\n%s", tt.faulty, dumpResults(report))
			}
			wantSliceGetterRecord(t, report, declarationOf(t, report, tt.healthy))
		})
	}
}

// TestValueTransferBrokenChain pins the concrete failure case: a redeclared
// name leaves the checker holding a usable type, types.Identical erases the
// alias a rejected chain leaves, and the duplicate reports its diagnostics at
// its second copy only, so neither the identity nor the checker's own resolution
// shows a declaration was sound. The invalid direct slice and pointer transfers —
// the getter over a faulty field, the transfer over a faulty parameter and the
// transfer whose rejected result spells the faulty chain, the pointer transfer
// over a faulty parameter and the one whose rejected result spells it — state no
// bound on their declaration or their sole return and no storage, and the copy
// over the faulty struct states nothing either. The healthy slice transfer, the
// healthy pointer transfer, the healthy getter and the healthy struct copy beside
// them keep their proofs, and the healthy field of a struct whose other field is
// faulty keeps its own. Every faulty and healthy name differs, so no assertion
// counts a shared name.
func TestValueTransferBrokenChain(t *testing.T) {
	src := decl(
		"type Bad = int",
		"type Bad = string",
		"type Wrap = Bad",
		"type Desc struct{ x Wrap }",
		"type Holder struct{ data []Wrap }",
		"func (h *Holder) Faulty() []int { return h.data }",
		"func Broken(data []Wrap) []int { return data }",
		"func Retyped(ints []int) []Wrap { return ints }",
		"func Ptr(v *Wrap) *int { return v }",
		"func Ret(w *int) *Wrap { return w }",
		"type Mixed struct{ good []int; bad []Wrap }",
		"func (m *Mixed) Keep() []int { return m.good }",
		"type Good struct{ data []int }",
		"func (g *Good) Sound() []int { return g.data }",
		"func Fine(xs []int) []int { return xs }",
		"func Pass(p *int) *int { return p }",
		"func CopyGood(desc Desc) Desc { return desc }",
		"type GoodDesc struct{ a, b int }",
		"func CopyHealthy(d GoodDesc) GoodDesc { return d }",
	)
	report, _ := analyzeSource(t, src)
	if !report.IllTyped {
		t.Fatalf("the fixture should be ill typed: %v", report.TypeErrors)
	}
	if len(report.TypeErrors) != 2 {
		t.Errorf("the fixture reports %d type errors, want the duplicate alone: %v",
			len(report.TypeErrors), report.TypeErrors)
	}
	// The invalid transfers state no bound on their declaration or their sole
	// return, and no storage: the proof claims the declared type, the faulty
	// chain reaches both sides of the transfer, and no fallback may fabricate a
	// bound from the type the checker recovered for a rejected declaration.
	for _, tt := range []struct{ name, closing string }{
		{"Faulty", "return h.data"},
		{"Broken", "return data"},
		{"Retyped", "return ints"},
		{"Ptr", "return v"},
		{"Ret", "return w"},
		{"CopyGood", "return desc"},
	} {
		declaration := declarationOf(t, report, tt.name)
		if got := describeBound(declaration); got != boundUnknown {
			t.Errorf("%s: bound = %s, want %s\n  reason: %s", tt.name, got, boundUnknown, declaration.Reason)
		}
		if declaration.Space != nil {
			t.Errorf("%s states space beside the faulty chain:\n%s", tt.name, dumpResults(report))
		}
		if got := describeBound(wantResult(t, report, src, analysis.TargetStatement, tt.closing)); got != boundUnknown {
			t.Errorf("%s statement %q: bound = %s, want %s", tt.name, tt.closing, got, boundUnknown)
		}
	}
	// The healthy neighbors keep their proofs: the getter over the healthy field
	// and the getter over the healthy field of the struct that also holds the
	// faulty one each state the slice getter record, the slice transfer states
	// the transfer record, and the struct copy states the struct record.
	if got := describeBound(declarationOf(t, report, "Sound")); got != establishedBound {
		t.Errorf("Sound: bound = %s, want %s\n  reason: %s", got, establishedBound, declarationOf(t, report, "Sound").Reason)
	}
	wantSliceGetterRecord(t, report, declarationOf(t, report, "Sound"))
	if got := describeBound(declarationOf(t, report, "Keep")); got != establishedBound {
		t.Errorf("Keep: bound = %s, want %s\n  reason: %s", got, establishedBound, declarationOf(t, report, "Keep").Reason)
	}
	wantSliceGetterRecord(t, report, declarationOf(t, report, "Keep"))
	if got := describeBound(declarationOf(t, report, "Fine")); got != establishedBound {
		t.Errorf("Fine: bound = %s, want %s\n  reason: %s", got, establishedBound, declarationOf(t, report, "Fine").Reason)
	}
	wantTransferRecord(t, report, declarationOf(t, report, "Fine"), transferSliceFact)
	if got := describeBound(declarationOf(t, report, "Pass")); got != establishedBound {
		t.Errorf("Pass: bound = %s, want %s\n  reason: %s", got, establishedBound, declarationOf(t, report, "Pass").Reason)
	}
	wantTransferRecord(t, report, declarationOf(t, report, "Pass"), transferPointerFact)
	if got := describeBound(declarationOf(t, report, "CopyHealthy")); got != establishedBound {
		t.Errorf("CopyHealthy: bound = %s, want %s\n  reason: %s", got, establishedBound, declarationOf(t, report, "CopyHealthy").Reason)
	}
	wantTransferRecord(t, report, declarationOf(t, report, "CopyHealthy"), transferStructFact)
}

// TestValueTransferStructParameterAdmission pins the struct parameter the
// single-result return rule admits: only in the direct single-parameter transfer
// the storage rule states. Global returns a package variable and Root a field of
// one beside their struct parameter, so neither is the transfer the rule admits,
// and both state no bound whatever the initialization states; the transfer beside
// them keeps its proof.
func TestValueTransferStructParameterAdmission(t *testing.T) {
	for _, tt := range []struct {
		name     string
		init     string
		illTyped bool
	}{
		{"an invalid initialization", " = 12", true},
		{"a valid initialization", "", false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			src := decl(
				"type S struct{ a int }",
				"var y S"+tt.init,
				"func Global(d S) S { return y }",
				"type Container struct{ f S }",
				"var z Container"+tt.init,
				"func Root(d S) S { return z.f }",
				"func Transfer(d S) S { return d }",
			)
			report, _ := analyzeSource(t, src)
			if report.IllTyped != tt.illTyped {
				t.Fatalf("ill typed = %v, want %v: %v", report.IllTyped, tt.illTyped, report.TypeErrors)
			}
			for _, name := range []string{"Global", "Root"} {
				declaration := declarationOf(t, report, name)
				if got := describeBound(declaration); got != boundUnknown {
					t.Errorf("%s: bound = %s, want %s\n  reason: %s", name, got, boundUnknown, declaration.Reason)
				}
				if declaration.Space != nil {
					t.Errorf("%s states space beside the untransferred root: %+v", name, declaration.Space)
				}
			}
			transfer := declarationOf(t, report, "Transfer")
			if got := describeBound(transfer); got != establishedBound {
				t.Errorf("Transfer: bound = %s, want %s\n  reason: %s", got, establishedBound, transfer.Reason)
			}
			wantTransferRecord(t, report, transfer, transferStructFact)
		})
	}
}

// TestValueTransferBrokenDerivation keeps the graph boundary: a getter over a
// receiver the faulty chain reaches states no record, a field over a faulty name
// states no record, and the sound getter beside them keeps its proof.
func TestValueTransferBrokenDerivation(t *testing.T) {
	src := decl(
		"type Data struct{ data []int }",
		"type Base Data",
		"type Base string",
		"type R Base",
		"type Box struct{ data []int }",
		"type Broken int",
		"type Broken string",
		"type Faulty struct{ data []Broken }",
		"func (r *R) Read() []int { return r.data }",
		"func (b *Box) Items() []int { return b.data }",
		"func (f *Faulty) Faulty() []Broken { return f.data }",
	)
	report, _ := analyzeSource(t, src)
	if !report.IllTyped {
		t.Fatalf("the fixture should be ill typed: %v", report.TypeErrors)
	}
	if space := declarationOf(t, report, "Read").Space; space != nil {
		t.Errorf("a getter over a derived receiver states space: %+v", space)
	}
	if space := declarationOf(t, report, "Faulty").Space; space != nil {
		t.Errorf("a getter over a faulty field states space: %+v", space)
	}
	wantSliceGetterRecord(t, report, declarationOf(t, report, "Items"))
}

// TestValueTransferPackageSiblings reads the transfers under a package
// selection: the types live in one file and the declarations in another, both
// orders carry the same proof, and the single-file analysis cannot resolve the
// sibling type and states no record.
func TestValueTransferPackageSiblings(t *testing.T) {
	const types = "type Desc struct{ a, b int }\n\ntype Holder struct{ data []int }"
	const use = "func CopyDesc(d Desc) Desc { return d }\n\nfunc Identity(d []int) []int { return d }\n\n" +
		"func (h *Holder) Items() []int { return h.data }"
	for _, paths := range [][2]string{{"a.go", "z.go"}, {"z.go", "a.go"}} {
		files, set := syntax.DiscoverTogether([]source.Snapshot{
			packageInput(paths[0], types),
			packageInput(paths[1], use),
		})
		report := packageReports(t, files, set)[1]
		wantTransferRecord(t, report, declarationOf(t, report, "CopyDesc"), transferStructFact)
		wantTransferRecord(t, report, declarationOf(t, report, "Identity"), transferSliceFact)
		wantSliceGetterRecord(t, report, declarationOf(t, report, "Items"))
	}
	// The single-file analysis cannot resolve the sibling type.
	isolated, err := analysis.Analyze(discoverSource(t, "package p\n"+use))
	if err != nil {
		t.Fatal(err)
	}
	if !isolated.IllTyped {
		t.Fatal("the isolated fixture should not resolve the sibling type")
	}
	if space := declarationOf(t, isolated, "CopyDesc").Space; space != nil {
		t.Errorf("the isolated analysis states space: %+v", space)
	}
}
