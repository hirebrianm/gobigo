package main

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/checkreport"
)

// nilRecorderSource is one clean package: a nil comparison and a nil-guarded
// return over a pointer receiver.
const nilRecorderSource = `package p

// Recorder records one event.
type Recorder struct {
	enabled bool
	id      string
}

// Enabled reports whether the recorder is active.
func (r *Recorder) Enabled() bool { return r != nil && r.enabled }

// ID returns the event id, or "" when the recorder is nil.
func (r *Recorder) ID() string {
	if r == nil {
		return ""
	}
	return r.id
}
`

// packageSettledClause is the active-set evidence the package run states in
// place of the unchecked-sibling assumptions, shared by every package
// settlement test.
const packageSettledClause = "every active non-test Go file of the directory was checked together"

// lenUnnamedShadowClause is the wording a bare slice-length read keeps in
// place of the named len shadow assumption.
const lenUnnamedShadowClause = "the predeclared name is not shadowed"

// findingsByName indexes a report's findings and verifies they carry exactly
// the wanted names, each once.
func findingsByName(t *testing.T, doc checkreport.Report, want []string) map[string]checkreport.Finding {
	t.Helper()
	names := make([]string, 0, len(doc.Findings))
	byName := make(map[string]checkreport.Finding, len(doc.Findings))
	for _, finding := range doc.Findings {
		names = append(names, finding.Name)
		byName[finding.Name] = finding
	}
	slices.Sort(names)
	expected := slices.Clone(want)
	slices.Sort(expected)
	if !slices.Equal(names, expected) {
		t.Errorf("findings = %+v, want exactly %v", names, want)
	}
	return byName
}

// assumptionNames reports whether the kept assumptions name the built-in.
// Every shadow assumption names its built-in, except the bare slice-length
// read, which keeps the unnamed len wording the shadow-clause check pins.
func assumptionNames(assumptions []string, key string) bool {
	for _, assumption := range assumptions {
		if strings.Contains(assumption, key) ||
			(key == "len" && strings.Contains(assumption, lenUnnamedShadowClause)) {
			return true
		}
	}
	return false
}

// TestPackageJSONEvidence covers the settled JSON evidence for every package
// settlement in one table: each fixture runs check --json in both modes, the
// package run reports exactly its settled names once each with the active-set
// evidence naming every built-in the finding replaced, and the isolated run
// keeps exactly one shadow assumption per name stating the matching wording,
// so a missing, mistaken or mistakenly settled individual result fails its
// row.
func TestPackageJSONEvidence(t *testing.T) {
	for _, tc := range []struct {
		name   string
		files  map[string]string
		target string
		// names maps each settled finding name to the exact built-in names
		// its package evidence must state beside the active-set clause, a
		// predeclared type name included. The isolated run keeps exactly
		// one shadow assumption per name, so the map also fixes the
		// expected assumption count.
		names map[string][]string
		// shadowClause is the wording every shadow assumption states.
		shadowClause string
		// refused is the unchecked-sibling wording the settled package
		// report must not keep; only the nil settlement states one.
		refused string
	}{
		{
			name:   "nil proofs",
			files:  map[string]string{"recorder.go": nilRecorderSource},
			target: "recorder.go",
			names: map[string][]string{
				"func (*Recorder) Enabled": {"nil"},
				"func (*Recorder) ID":      {"nil"},
			},
			shadowClause: "the predeclared nil is not shadowed by a declaration in another file of the same package",
			refused:      "no file outside the checked set shadows the predeclared nil",
		},
		{
			name:   "len and cap descriptor reads",
			files:  map[string]string{"heap.go": lenDescriptorSource, "counts.go": lenCountsSource},
			target: "heap.go",
			names: map[string][]string{
				"func (*Heap) Len":       {"len"},
				"func (*Heap) Size":      {"cap"},
				"func (*Heap) Empty":     {"len"},
				"func (*Page) IsPartial": {"len"},
				"func (*Page) Label":     {"len"},
				"func (*Page) Ready":     {"nil"},
				"func Fit":               {"nil", "len", "cap"},
			},
			shadowClause: "is not shadowed by a declaration in another file of the same package",
		},
		{
			name:   "a narrowing scalar conversion",
			files:  map[string]string{"window.go": conversionWindowSource},
			target: "window.go",
			names: map[string][]string{
				"func (*Window) Span": {"type int"},
			},
			shadowClause: "no unchecked source shadows the predeclared type int",
		},
		{
			name:   "a clamped length read",
			files:  map[string]string{"clamp.go": minMaxClampSource},
			target: "clamp.go",
			names: map[string][]string{
				"func Limit": {"len", "min", "max"},
			},
			shadowClause: "is not shadowed by a declaration in another file of the same package",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			workspace(t, tc.files)
			names := make([]string, 0, len(tc.names))
			for name := range tc.names {
				names = append(names, name)
			}
			slices.Sort(names)

			out, _, code := execute(t, "check", "--package", "--json", "--max-time="+budgetToken, tc.target)
			if code != exitSuccess {
				t.Fatalf("package exit %d, want %d\n%s", code, exitSuccess, out)
			}
			doc := decodeCheckJSON(t, out)
			if doc.Mode != "package" || doc.Outcome != "pass" {
				t.Errorf("mode/outcome = %q/%q, want package/pass", doc.Mode, doc.Outcome)
			}
			if tc.refused != "" && strings.Contains(out, tc.refused) {
				t.Errorf("the settled JSON report keeps the unchecked-sibling wording %q:\n%s", tc.refused, out)
			}
			byName := findingsByName(t, doc, names)
			for _, name := range names {
				finding := byName[name]
				if finding.Verdict != "within" || finding.Time.Certainty != "established" ||
					len(finding.Time.Assumptions) != 0 || len(finding.Time.Dimensions) != 0 {
					t.Errorf("%s = %+v, want an established assumption-free bound", name, finding)
					continue
				}
				if strings.Contains(finding.Reason, "shadow") {
					t.Errorf("the settled reason still claims a shadow: %q", finding.Reason)
				}
				evidence := strings.Join(finding.Time.Evidence, " ")
				if !strings.Contains(evidence, packageSettledClause) {
					t.Errorf("%s evidence does not record the active set: %v", name, finding.Time.Evidence)
				}
				for _, key := range tc.names[name] {
					if want := "predeclared " + key + " in this build context"; !strings.Contains(evidence, want) {
						t.Errorf("%s evidence does not name the settled %s: %v", name, key, finding.Time.Evidence)
					}
				}
			}

			out, _, code = execute(t, "check", "--json", "--max-time="+budgetToken, tc.target)
			if code != checkInconclusive {
				t.Fatalf("isolated exit %d, want %d\n%s", code, checkInconclusive, out)
			}
			doc = decodeCheckJSON(t, out)
			if doc.Mode != "file" || doc.Outcome != "inconclusive" {
				t.Errorf("mode/outcome = %q/%q, want file/inconclusive", doc.Mode, doc.Outcome)
			}
			isolated := findingsByName(t, doc, names)
			for _, name := range names {
				finding := isolated[name]
				if finding.Verdict != "inconclusive" || finding.Time.Certainty != "conditional" {
					t.Errorf("isolated %s = %+v, want a conditional inconclusive bound", name, finding)
					continue
				}
				keys := tc.names[name]
				if got := len(finding.Time.Assumptions); got != len(keys) {
					t.Errorf("isolated %s keeps %d assumptions, want %d", name, got, len(keys))
					continue
				}
				for _, assumption := range finding.Time.Assumptions {
					if !strings.Contains(assumption, tc.shadowClause) {
						t.Errorf("isolated %s keeps the wrong shadow assumption: %q", name, assumption)
					}
				}
				for _, key := range keys {
					if !assumptionNames(finding.Time.Assumptions, key) {
						t.Errorf("isolated %s does not name the kept %s assumption: %q", name, key, finding.Time.Assumptions)
					}
				}
			}
		})
	}
}

func nilEntry(t *testing.T, src, name string) string {
	t.Helper()
	return fmt.Sprintf("func (*Recorder) %s, line %d:", name, lineOf(t, src, "func (r *Recorder) "+name+"("))
}

// TestPackageNilProofVersusIsolated covers the headline behavior: the package
// run settles the nil proofs over the whole active directory, the isolated run
// keeps its assumption, and a constant budget passes only the settled bound.
func TestPackageNilProofVersusIsolated(t *testing.T) {
	workspace(t, map[string]string{"recorder.go": nilRecorderSource})
	enabled := nilEntry(t, nilRecorderSource, "Enabled")
	id := nilEntry(t, nilRecorderSource, "ID")

	out, _, code := execute(t, "analyze", "--package", "recorder.go")
	if code != exitSuccess {
		t.Fatalf("exit %d, stderr %q", code, out)
	}
	flat := flatten(out)
	for _, entry := range []string{enabled, id} {
		if !strings.Contains(flat, entry+" Θ(1)") || strings.Contains(flat, entry+" Θ(1) (conditional)") {
			t.Errorf("analyze --package: %q not established in %s", entry, out)
		}
	}

	out, _, code = execute(t, "analyze", "recorder.go")
	if code != exitSuccess {
		t.Fatalf("exit %d", code)
	}
	if !strings.Contains(flatten(out), enabled+" Θ(1) (conditional)") {
		t.Errorf("isolated analyze lost the conditional bound: %s", out)
	}

	out, _, code = execute(t, "explain", "--package", "recorder.go")
	if code != exitSuccess {
		t.Fatalf("exit %d", code)
	}
	if !strings.Contains(flatten(out), packageSettledClause) {
		t.Errorf("explain --package does not record the active set: %s", out)
	}

	out, _, code = execute(t, "explain", "recorder.go")
	if code != exitSuccess {
		t.Fatalf("exit %d", code)
	}
	flat = flatten(out)
	if !strings.Contains(flat, "conditional on") || !strings.Contains(flat, "another file of the same package") {
		t.Errorf("isolated explain lost the nil assumption: %s", out)
	}

	if _, _, code = execute(t, "check", "--package", "--max-time=constant", "recorder.go"); code != exitSuccess {
		t.Errorf("check --package exit %d, want %d", code, exitSuccess)
	}
	if _, _, code = execute(t, "check", "--max-time=constant", "recorder.go"); code != checkInconclusive {
		t.Errorf("isolated check exit %d, want %d", code, checkInconclusive)
	}
}

// TestPackageGeneratedNilSibling keeps a generated sibling as context: the
// checker resolves the binding it declares, the nil tests lose their bound,
// and nothing is settled. The isolated run, which never reads the sibling,
// keeps its conditional proof.
func TestPackageGeneratedNilSibling(t *testing.T) {
	workspace(t, map[string]string{
		"recorder.go": nilRecorderSource,
		"gen.go":      "// Code generated by tool. DO NOT EDIT.\n\npackage p\n\nvar nil *Recorder\n",
	})
	enabled := nilEntry(t, nilRecorderSource, "Enabled")
	out, _, code := execute(t, "analyze", "--package", "recorder.go")
	if code != exitSuccess {
		t.Fatalf("exit %d", code)
	}
	if !strings.Contains(flatten(out), enabled+" unknown") {
		t.Errorf("analyze --package: %q not unknown beside the generated binding: %s", enabled, out)
	}
	out, _, code = execute(t, "analyze", "recorder.go")
	if code != exitSuccess {
		t.Fatalf("exit %d", code)
	}
	if !strings.Contains(flatten(out), enabled+" Θ(1) (conditional)") {
		t.Errorf("isolated analyze lost the conditional bound: %s", out)
	}
}

// TestPackageLocalNilBindingRefuses covers the local shadow: a context file
// that binds nil locally keeps the whole directory conditional, even at a
// declaration whose own reference resolved to the predeclared nil.
func TestPackageLocalNilBindingRefuses(t *testing.T) {
	workspace(t, map[string]string{
		"recorder.go": nilRecorderSource,
		"local.go": "package p\n\nfunc Uses(r *Recorder) bool {\n" +
			"\tif r == nil {\n\t\treturn false\n\t}\n" +
			"\tnil := r.enabled\n\t_ = nil\n\treturn true\n}\n",
	})
	enabled := nilEntry(t, nilRecorderSource, "Enabled")
	out, _, code := execute(t, "analyze", "--package", "recorder.go")
	if code != exitSuccess {
		t.Fatalf("exit %d", code)
	}
	if !strings.Contains(flatten(out), enabled+" Θ(1) (conditional)") {
		t.Errorf("analyze --package settled beside a local nil binding: %s", out)
	}
}

// TestPackageInactiveAndTestFileShadows covers the exclusion boundary: a file
// outside the active set, by build constraint or by test suffix, cannot
// shadow nil in this build context, so the proof still settles.
func TestPackageInactiveAndTestFileShadows(t *testing.T) {
	workspace(t, map[string]string{
		"recorder.go":   nilRecorderSource,
		"ignore.go":     "//go:build ignore\n\npackage p\n\nvar nil *Recorder\n",
		"extra_test.go": "package p\n\nvar nil *Recorder\n",
	})
	enabled := nilEntry(t, nilRecorderSource, "Enabled")
	out, _, code := execute(t, "analyze", "--package", "recorder.go")
	if code != exitSuccess {
		t.Fatalf("exit %d", code)
	}
	flat := flatten(out)
	if !strings.Contains(flat, enabled+" Θ(1)") || strings.Contains(flat, enabled+" Θ(1) (conditional)") {
		t.Errorf("analyze --package: %q not established beside inactive shadows: %s", enabled, out)
	}
	if _, _, code = execute(t, "check", "--package", "--max-time=constant", "recorder.go"); code != exitSuccess {
		t.Errorf("check --package exit %d, want %d", code, exitSuccess)
	}
}

// TestPackageGuardedConstructorStaysConditional covers the mixed proof: the
// nil shadow settles, the independent storage assumption keeps the constructor
// conditional, and the constant budget stays inconclusive.
func TestPackageGuardedConstructorStaysConditional(t *testing.T) {
	src := "package p\n\n// Recorder records one event.\ntype Recorder struct{ enabled bool }\n\n" +
		"// NewRecorder returns a fresh recorder, or nil for a nil seed.\n" +
		"func NewRecorder(seed *Recorder) *Recorder {\n\tif seed == nil {\n\t\treturn nil\n\t}\n\treturn &Recorder{enabled: true}\n}\n"
	workspace(t, map[string]string{"constructor.go": src})
	declared := fmt.Sprintf("func NewRecorder, line %d:", lineOf(t, src, "func NewRecorder("))

	out, _, code := execute(t, "analyze", "--package", "constructor.go")
	if code != exitSuccess {
		t.Fatalf("exit %d", code)
	}
	if !strings.Contains(flatten(out), declared+" Θ(1) (conditional)") {
		t.Errorf("analyze --package: %q not conditional: %s", declared, out)
	}

	out, _, code = execute(t, "explain", "--package", "constructor.go")
	if code != exitSuccess {
		t.Fatalf("exit %d", code)
	}
	flat := flatten(out)
	if !strings.Contains(flat, "obtaining storage for this one fixed-size value succeeds") {
		t.Errorf("explain --package lost the storage assumption: %s", out)
	}
	if !strings.Contains(flat, packageSettledClause) {
		t.Errorf("explain --package does not record the active set: %s", out)
	}

	if _, _, code = execute(t, "check", "--package", "--max-time=constant", "constructor.go"); code != checkInconclusive {
		t.Errorf("check --package exit %d, want %d", code, checkInconclusive)
	}
}

// TestPackageContextSuppliesType covers the selection: the sibling type is
// context, the selected declaration settles over it, and the isolated run,
// which cannot resolve the type, stays unknown.
func TestPackageContextSuppliesType(t *testing.T) {
	types := "package p\n\n// Recorder records one event.\ntype Recorder struct{ enabled bool }\n"
	use := "package p\n\n// Enabled reports whether the recorder is active.\nfunc Enabled(r *Recorder) bool { return r != nil && r.enabled }\n"
	workspace(t, map[string]string{"types.go": types, "use.go": use})
	enabled := fmt.Sprintf("func Enabled, line %d:", lineOf(t, use, "func Enabled("))

	out, _, code := execute(t, "analyze", "--package", "use.go")
	if code != exitSuccess {
		t.Fatalf("exit %d", code)
	}
	flat := flatten(out)
	if !strings.Contains(flat, enabled+" Θ(1)") || strings.Contains(flat, enabled+" Θ(1) (conditional)") {
		t.Errorf("analyze --package: %q not established over the context type: %s", enabled, out)
	}
	if !strings.Contains(out, "types.go") {
		t.Errorf("analyze --package does not list the context file: %s", out)
	}

	out, _, code = execute(t, "analyze", "use.go")
	if code != exitSuccess {
		t.Fatalf("exit %d", code)
	}
	if !strings.Contains(flatten(out), enabled+" unknown") {
		t.Errorf("isolated analyze: %q not unknown without the context type: %s", enabled, out)
	}
}
