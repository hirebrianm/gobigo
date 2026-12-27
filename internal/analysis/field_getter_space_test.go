package analysis_test

import (
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/analysis"
	"github.com/hirebrianm/gobigo/internal/source"
	"github.com/hirebrianm/gobigo/internal/syntax"
)

// The two clauses of the frame fact every supported getter states. The returned form
// is named per shape, so the string rows read the descriptor wording and the numeric
// rows the scalar wording.
var fieldGetterFrame = []string{
	"one logical call frame holding the pointer receiver",
	"excluding the inputs and the result",
}

// fieldGetterForbidden holds the words a storage record for this shape never uses:
// the record proves two constant measures and nothing about allocation, safety,
// retention, concurrency, physical bytes, the stack or a total.
var fieldGetterForbidden = []string{"allocat", "safe", "retain", "concurren", "physical", "stack", "total", "nil"}

// wantFieldGetterSpace asserts the record one supported getter states, that the
// storage rule left the function's time proof alone, and that the return statement
// beside it carries no storage measure of its own. want is the wording the returned
// form states.
func wantFieldGetterSpace(t *testing.T, report analysis.Report, src, function, returned, want string) {
	t.Helper()
	declaration := declarationOf(t, report, function)
	space := declaration.Space
	if space == nil {
		t.Fatalf("%s states no space:\n%s", function, dumpResults(report))
	}
	if got := describeBound(declaration); got != establishedBound {
		t.Errorf("%s: time = %s, want %s\n  reason: %s", function, got, establishedBound, declaration.Reason)
	}
	if !space.Supported() {
		t.Errorf("%s: the record is not supported", function)
	}
	if space.Scope != analysis.SpaceScope {
		t.Errorf("%s: scope = %q, want %q", function, space.Scope, analysis.SpaceScope)
	}
	if space.Total != nil || space.Stack != nil || space.CumulativeAllocation != nil {
		t.Errorf("%s: the record claims a measure it does not prove: %+v", function, space)
	}
	wantMeasure(t, "additional space", space.Additional)
	wantMeasure(t, "output space", space.Output)
	joined := strings.Join(space.Evidence, " ")
	for _, phrase := range fieldGetterFrame {
		if !strings.Contains(joined, phrase) {
			t.Errorf("%s: the record lacks %q:\n%s", function, phrase, joined)
		}
	}
	if !strings.Contains(joined, want) {
		t.Errorf("%s: the record lacks the returned form %q:\n%s", function, want, joined)
	}
	for _, phrase := range fieldGetterForbidden {
		if strings.Contains(joined, phrase) {
			t.Errorf("%s: the record carries %q:\n%s", function, phrase, joined)
		}
	}
	// The frame and the returned form are the whole proof, so neither measure repeats
	// the other's fact and the body holds no record of its own.
	if len(space.Evidence) != 2 || len(space.Additional.Evidence) != 1 || len(space.Output.Evidence) != 1 ||
		space.Additional.Evidence[0] != space.Evidence[0] || space.Output.Evidence[0] != space.Evidence[1] {
		t.Errorf("%s: the record states its facts twice: %+v", function, space)
	}
	wantNoCarriedFacts(t, wantAt(t, report, src, analysis.TargetStatement, returned, establishedBound))
}

// TestFieldGetterSpacePositives covers the motivating declaration and the scalar
// families the rule reads, each beside the receiver's own other fields. The string
// form states the descriptor, and every predeclared fixed-width scalar states the
// copied value.
func TestFieldGetterSpacePositives(t *testing.T) {
	const descriptor = "the one string descriptor copied into the result"
	const scalar = "the one fixed-width scalar the field holds"
	tests := []struct{ name, decl, function, method, want string }{
		{"string", "type Options struct{ label string; count int }", "Label",
			"func (o *Options) Label() string { return o.label }", descriptor},
		{"int", "type Options struct{ label string; count int }", "Count",
			"func (o *Options) Count() int { return o.count }", scalar},
		{"int64", "type Sizes struct{ width int64 }", "Width",
			"func (s *Sizes) Width() int64 { return s.width }", scalar},
		{"byte", "type Codes struct{ code byte }", "Code",
			"func (c *Codes) Code() byte { return c.code }", scalar},
		{"bool", "type Flags struct{ ready bool }", "Ready",
			"func (f *Flags) Ready() bool { return f.ready }", scalar},
		{"rune", "type Glyphs struct{ glyph rune }", "Glyph",
			"func (g *Glyphs) Glyph() rune { return g.glyph }", scalar},
		{"float64", "type Ratios struct{ ratio float64 }", "Ratio",
			"func (r *Ratios) Ratio() float64 { return r.ratio }", scalar},
		{"exported field", "type Options struct{ Label string }", "Title",
			"func (o *Options) Title() string { return o.Label }", descriptor},
		{"blank fields beside the read one", "type Options struct{ _ int; count int }", "Count",
			"func (o *Options) Count() int { return o.count }", scalar},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			src := decl(tt.decl, tt.method)
			report, _ := analyzeSource(t, src)
			if report.IllTyped {
				t.Fatalf("unexpected type errors: %v\n  source: %s", report.TypeErrors, src)
			}
			wantFieldGetterSpace(t, report, src, tt.function, bodyReturn(tt.method), tt.want)
		})
	}
}

// bodyReturn reads the one return of a one-line method spelling, so a table row
// carries the declaration and not its anchor twice.
func bodyReturn(method string) string {
	body := method[strings.Index(method, "{ ")+2:]
	return strings.TrimSuffix(body, " }")
}

// fieldGetterRefusals holds the well-typed near misses. Every one states no storage:
// the rule reads the receiver's own pointer, the one direct field the receiver's own
// struct declares, a predeclared scalar or string type on each of the field and the
// result, the exact declared result and a body of exactly that one return, under a
// non-blank method name. Each row also names the time bound the existing rules prove
// for it, which the storage rule leaves alone.
const fieldGetterRefusals = `package demo

type Pair struct{ count int }
type Inner struct{ label string }
type Base struct{ count int }
type Count int
type Text string
type Row struct{ title string; int }
type Alias = string
type Width = int
type Wrapped struct{ title Alias }

type Options struct {
	label string
	count int
	inner Inner
	Base
}

type Derived struct {
	Base
	label string
}

type Tally struct{ count Count }
type Tagged struct{ label Text }
type Slot[T any] struct{ count int }

var other Pair

// A value receiver is not the pointer receiver this rule reads.
func (p Pair) Count() int { return p.count }

// A generic receiver leaves the shape.
func (s *Slot[T]) Count() int { return s.count }

// The field is a defined scalar, not the predeclared one.
func (t *Tally) Count() Count { return t.count }

// The field is a defined string, not the predeclared one.
func (t *Tagged) Label() Text { return t.label }

// The field is promoted, so its index path is longer than one.
func (d *Derived) Count() int { return d.count }

// The path reaches through another field of the receiver.
func (o *Options) Label() string { return o.inner.label }

// The base is another variable, not the receiver.
func (o *Options) Else() int { return other.count }

// The body returns a constant instead of a field.
func (p *Pair) Text() string { return "pair" }

// The body returns a method value.
func (o *Options) Run() func() string { return o.Label }

// The body converts the field instead of returning it.
func (t *Tally) Wide() int { return int(t.count) }

// The result is named.
func (p *Pair) Named() (count int) { return p.count }

// The body computes instead of returning one field.
func (p *Pair) Scaled(step int) int { return p.count + step }

// One parameter is enough to leave the parameterless shape.
func (p *Pair) Stepped(step int) int { return p.count }

// The body binds the field to a local first.
func (o *Options) Both() string { text := o.label; return text }

// A guard adds a statement the one-return body refuses.
func (o *Options) Guarded() string { if o == nil { return "" }; return o.label }

// The result is a wider type than the field, so the two types differ.
func (p Pair) Wide64() int64 { return int64(p.count) }

// The method name is blank, so no named declaration carries the record.
func (r *Row) _() string { return r.title }

// The result is a user alias, not the predeclared type.
func (r *Row) Aliased() Alias { return r.title }

// The result is a user alias of a scalar, not the predeclared one.
func (p *Pair) Wide() Width { return p.count }

// The field is a user alias, not the predeclared type.
func (w *Wrapped) Title() string { return w.title }

// The field is embedded, not one the declaration names.
func (r *Row) Embedded() int { return r.int }
`

// TestFieldGetterSpaceRefusals asserts every well-typed near miss states no storage
// and keeps the time bound its own rule proves, from one analysis.
func TestFieldGetterSpaceRefusals(t *testing.T) {
	report, _ := analyzeSource(t, fieldGetterRefusals)
	if report.IllTyped {
		t.Fatalf("the refusals fixture must be well typed: %v", report.TypeErrors)
	}
	for _, tt := range []struct{ name, anchor, want string }{
		{"value receiver", "func (p Pair) Count", establishedBound},
		{"generic receiver", "func (s *Slot[T]) Count", establishedBound},
		{"defined scalar field", "func (t *Tally) Count", establishedBound},
		{"defined string field", "func (t *Tagged) Label", establishedBound},
		{"promoted field", "func (d *Derived) Count", establishedBound},
		{"nested path", "func (o *Options) Label", establishedBound},
		{"another variable", "func (o *Options) Else", establishedBound},
		{"constant return", "func (p *Pair) Text", establishedBound},
		{"method value", "func (o *Options) Run", boundUnknown},
		{"conversion", "func (t *Tally) Wide", conditionalBound},
		{"named result", "func (p *Pair) Named", establishedBound},
		{"computed body", "func (p *Pair) Scaled", establishedBound},
		{"one parameter", "func (p *Pair) Stepped", establishedBound},
		{"bound local", "func (o *Options) Both", boundUnknown},
		{"guarded body", "func (o *Options) Guarded", conditionalBound},
		{"wider result", "func (p Pair) Wide64", conditionalBound},
		{"blank method", "func (r *Row) _", establishedBound},
		{"alias result", "func (r *Row) Aliased", establishedBound},
		{"alias scalar result", "func (p *Pair) Wide", establishedBound},
		{"alias field", "func (w *Wrapped) Title", establishedBound},
		{"embedded field", "func (r *Row) Embedded", establishedBound},
	} {
		t.Run(tt.name, func(t *testing.T) {
			result := wantAt(t, report, fieldGetterRefusals, analysis.TargetFunction, tt.anchor, tt.want)
			if result.Space != nil {
				t.Errorf("%s states space: %+v", tt.anchor, result.Space)
			}
		})
	}
}

// TestFieldGetterSpaceRefusesBrokenDeclarations covers the false proof the
// checker's recovery made possible: a faulty field, a duplicated receiver spec and an
// ill-typed body each still leave the checker holding a usable type, so only the
// broken-spec indexes and the declaration's own diagnostics turn the proof away. A
// sound getter beside each faulty declaration keeps its record.
func TestFieldGetterSpaceRefusesBrokenDeclarations(t *testing.T) {
	// Keep is the sound getter every fixture carries beside the faulty one, so a
	// faulty declaration is refused per name and never package wide.
	const keep = "type Keep struct{ count int }\n\nfunc (k *Keep) Value() int { return k.count }"
	for _, tt := range []struct{ name, broken, function, refused string }{
		{"duplicate field", "type Broken struct{ label string; X int; X string }", "Label",
			"func (b *Broken) Label() string { return b.label }"},
		{"duplicate receiver spec", "type Dup struct{ count int }\n\ntype Dup struct{ count int }", "Count",
			"func (d *Dup) Count() int { return d.count }"},
		{"ill-typed body", "type Options struct{ label string; count int }", "Wrong",
			"func (o *Options) Wrong() int { return o.label }"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			src := decl(tt.broken, keep, tt.refused)
			report, _ := analyzeSource(t, src)
			if !report.IllTyped {
				t.Fatalf("the checker must reject the fixture: %v", report.TypeErrors)
			}
			if space := declarationOf(t, report, tt.function).Space; space != nil {
				t.Errorf("%s states space beside a faulty declaration: %+v", tt.refused, space)
			}
			if space := declarationOf(t, report, "Value").Space; space == nil {
				t.Errorf("Value states no space:\n%s", dumpResults(report))
			}
		})
	}
}

// TestFieldGetterSpaceRefusesABrokenDerivation covers the false proof a derived
// receiver used to produce: a faulty base declaration leaves go/types holding a
// usable object for the name the receiver is declared over, so the refusal follows
// the declaration graph from the faulty name to the receiver, not the spelling of
// either. A parenthesized name, a chain, an alias, a receiver declared before its
// base and a faulty cycle are all refused, while the struct the chain reads and a
// getter derived independently from it keep their records.
func TestFieldGetterSpaceRefusesABrokenDerivation(t *testing.T) {
	for _, tc := range []struct{ name, types string }{
		{"one derived name", "type Data struct{ count int }\n\ntype Base Data\n\ntype Base string\n\ntype R Base"},
		{"a parenthesized name", "type Data struct{ count int }\n\ntype Base Data\n\ntype Base string\n\ntype R (Base)"},
		{"a chain of two", "type Data struct{ count int }\n\ntype Base Data\n\ntype Base string\n\ntype Mid Base\n\ntype R Mid"},
		{"through an alias", "type Data struct{ count int }\n\ntype Base Data\n\ntype Base string\n\ntype Alias = Base\n\ntype R Alias"},
		{"declared before its base", "type Data struct{ count int }\n\ntype R Base\n\ntype Base Data\n\ntype Base string"},
		{"a faulty cycle", "type Data struct{ count int }\n\ntype Ping Pong\n\ntype Pong Ping\n\ntype R Ping"},
		{
			"an instantiated base",
			"type Data[T any] struct{ count int }\n\ntype Base[T any] Data[T]\n\n" +
				"type Base[T any] string\n\ntype R Base[bool]",
		},
		{
			"a duplicate alias",
			"type Data struct{ count int }\n\ntype R = Data\n\ntype R = string",
		},
		{
			// The receiver's own name is sound and the faulty name hides behind a
			// slice alias, so neither the receiver's type nor its spelling shows it.
			"a faulty name behind a slice alias",
			"type Broken int\n\ntype Broken string\n\n" +
				"type Names = []Broken\n\ntype V[T any] struct{ count int }\n\n" +
				"type R V[Names]",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := decl(tc.types, "func (r *R) Read() int { return r.count }")
			report, _ := analyzeSource(t, src)
			if !report.IllTyped {
				t.Fatalf("the checker must reject the fixture: %v", report.TypeErrors)
			}
			if space := declarationOf(t, report, "Read").Space; space != nil {
				t.Errorf("a getter over a derived receiver states space: %+v", space)
			}
		})
	}
}

// TestFieldGetterSpaceKeepsASoundDerivation pins the boundary the graph must not
// cross: the struct a faulty chain reads stays usable, a getter over it and one over
// an independently derived type keep their records, a struct that merely mentions a
// faulty name in a field stays sound, and only the names the faulty declaration
// reaches lose theirs.
func TestFieldGetterSpaceKeepsASoundDerivation(t *testing.T) {
	src := decl("type Data struct{ count int }",
		"func (d *Data) Direct() int { return d.count }",
		"type Other Data",
		"func (o *Other) Independently() int { return o.count }",
		"type Base Data",
		"func (b *Base) ThroughBase() int { return b.count }",
		"type Broken Base", "type Broken Base",
		"type Derived Broken",
		"func (d *Derived) ThroughBroken() int { return d.count }",
		// A struct body is not walked, so a field over a faulty name is no
		// derivation, and a sound instantiation of the same base keeps its proof.
		"type Names = []Broken",
		"type Holder struct{ count int; extra Names }",
		"func (h *Holder) Unrelated() int { return h.count }",
		"type Box[T any] struct{ count int }",
		"type Tainted Box[Names]",
		"func (t *Tainted) Faulty() int { return t.count }",
		"type Fresh Box[int]",
		"func (f *Fresh) Sound() int { return f.count }")
	report, _ := analyzeSource(t, src)
	if !report.IllTyped {
		t.Fatalf("the checker must reject the faulty declaration: %v", report.TypeErrors)
	}
	for _, name := range []string{"Direct", "Independently", "ThroughBase", "Unrelated", "Sound"} {
		if space := declarationOf(t, report, name).Space; space == nil {
			t.Errorf("%s states no space beside a faulty declaration:\n%s", name, dumpResults(report))
		}
	}
	for _, name := range []string{"ThroughBroken", "Faulty"} {
		if space := declarationOf(t, report, name).Space; space != nil {
			t.Errorf("%s: a getter over a derived receiver states space: %+v", name, space)
		}
	}
}

// TestFieldGetterSpaceSiblingBrokenDerivation reads the same graph under a package
// selection, where the faulty base, the derived receiver type and the getters live in
// three different files, so the closure cannot rest on one file's declarations. Both
// file orders carry the same proof, and a getter over the sound struct the chain reads
// keeps its record.
func TestFieldGetterSpaceSiblingBrokenDerivation(t *testing.T) {
	const base = "type Data struct{ count int }\n\ntype Base Data\n\ntype Base string"
	const derived = "type Mid = (Base)\n\ntype R Mid\n\ntype Fine Data"
	use := "func (r *R) Read() int { return r.count }" +
		"\n\nfunc (f *Fine) OK() int { return f.count }"
	for _, paths := range [][2]string{{"a.go", "z.go"}, {"z.go", "a.go"}} {
		files, set := syntax.DiscoverTogether([]source.Snapshot{
			packageInput(paths[0], base),
			packageInput(paths[1], derived),
			packageInput("m.go", use),
		})
		report := packageReports(t, files, set)[2]
		if space := declarationOf(t, report, "Read").Space; space != nil {
			t.Errorf("%s-%s: a getter over a derived receiver states space beside a faulty sibling chain: %+v",
				paths[0], paths[1], space)
		}
		if space := declarationOf(t, report, "OK").Space; space == nil {
			t.Errorf("%s-%s: OK states no space beside a faulty sibling chain:\n%s",
				paths[0], paths[1], dumpResults(report))
		}
	}
}

// TestFieldGetterSpaceSiblingBrokenAliasReceiver reads a faulty alias across a package
// selection: the receivers are written over the rejected alias itself and over a
// pointer alias of it, while the struct both unalias to stays sound, so the type the
// receiver resolves to cannot show the fault. Both spellings lose their record and a
// getter over the sound struct beside them keeps its own.
func TestFieldGetterSpaceSiblingBrokenAliasReceiver(t *testing.T) {
	const sound = "type Good struct{ n int }"
	const alias = "type Alias = Good\n\ntype Alias = string\n\ntype Indirect = *Alias"
	const use = "func (a *Alias) Read() int { return a.n }" +
		"\n\nfunc (i Indirect) Via() int { return i.n }" +
		"\n\nfunc (g *Good) Direct() int { return g.n }"
	for _, paths := range [][2]string{{"a.go", "z.go"}, {"z.go", "a.go"}} {
		files, set := syntax.DiscoverTogether([]source.Snapshot{
			packageInput(paths[0], sound),
			packageInput(paths[1], alias),
			packageInput("m.go", use),
		})
		report := packageReports(t, files, set)[2]
		for _, name := range []string{"Read", "Via"} {
			if space := declarationOf(t, report, name).Space; space != nil {
				t.Errorf("%s-%s: %s states space over a faulty alias receiver: %+v", paths[0], paths[1], name, space)
			}
		}
		if space := declarationOf(t, report, "Direct").Space; space == nil {
			t.Errorf("%s-%s: Direct states no space beside a faulty sibling alias:\n%s",
				paths[0], paths[1], dumpResults(report))
		}
	}
}

// TestFieldGetterSpaceSiblingType covers the declarations supplied by active sibling
// files: under a package selection the checker resolves the receiver in the sibling
// and the proof holds, while single-file analysis cannot resolve it and states no
// storage. A faulty sibling spec is read the same way from either file, so the proof
// never depends on which file holds the type.
func TestFieldGetterSpaceSiblingType(t *testing.T) {
	method := "func (o *Options) Label() string { return o.label }"
	files, set := syntax.DiscoverTogether([]source.Snapshot{
		packageInput("types.go", "type Options struct{ label string }"),
		packageInput("read.go", method),
	})
	isolated, err := analysis.Analyze(files[1])
	if err != nil {
		t.Fatal(err)
	}
	if !isolated.IllTyped {
		t.Fatal("the isolated fixture should not resolve the sibling type")
	}
	if space := declarationOf(t, isolated, "Label").Space; space != nil {
		t.Errorf("the isolated analysis states space: %+v", space)
	}
	declaration := declarationOf(t, packageReports(t, files, set)[1], "Label")
	if declaration.Space == nil || !declaration.Space.Supported() {
		t.Fatalf("package Label states no supported space:\n%s", dumpResults(packageReports(t, files, set)[1]))
	}
	for _, sibling := range []string{
		"type Options struct{ label string; X int; X string }",
		"type Options struct{ label string }\n\ntype Options struct{ label string }",
	} {
		broken, brokenSet := syntax.DiscoverTogether([]source.Snapshot{
			packageInput("types.go", sibling),
			packageInput("read.go", method),
		})
		if space := declarationOf(t, packageReports(t, broken, brokenSet)[1], "Label").Space; space != nil {
			t.Errorf("%s states space beside a faulty sibling spec: %+v", sibling, space)
		}
	}
}
