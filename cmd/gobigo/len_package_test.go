package main

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/checkreport"
)

// lenDescriptorSource is one self-contained clean package: a slice length and
// capacity read over a field, an empty-slice length read, a boolean guard of
// two length reads, a string length read, a nil comparison, and one
// declaration combining a nil test with both a length and a capacity read.
const lenDescriptorSource = `package p

// Heap is one item collection.
type Heap struct{ items []int }

// Len reports the number of items.
func (h *Heap) Len() int { return len(h.items) }

// Size reports the capacity.
func (h *Heap) Size() int { return cap(h.items) }

// Empty reports whether the heap holds no items.
func (h *Heap) Empty() bool { return len(h.items) == 0 }

// Page is one record.
type Page struct {
	Done bool
	A    []int
	B    []int
	Name string
	M    map[string]int
}

// IsPartial reports whether any field holds data.
func (r *Page) IsPartial() bool { return !r.Done && (len(r.A) > 0 || len(r.B) > 0) }

// Label reports the name length.
func (r *Page) Label() int { return len(r.Name) }

// Ready reports whether the record is complete.
func (r *Page) Ready() bool { return r != nil && r.Done }

// Fit reports whether the page can hold the slice.
func Fit(r *Page, xs []int) bool { return r != nil && len(r.A) >= 0 && cap(r.B) >= len(xs) }
`

// lenCountsSource holds the map length read beside the descriptor package. It
// keeps the entry-count assumption and never settles.
const lenCountsSource = `package p

// Count reports the map size.
func (r *Page) Count() int { return len(r.M) }
`

// lenSettledClause is the active-set evidence the package run states in place
// of the unchecked-sibling assumption for the len and cap reads.
const lenSettledClause = "every active non-test Go file of the directory was checked together"

// lenMapCountAssumption is what a map length read keeps beside the settled
// evidence.
const lenMapCountAssumption = "the map implementation maintains an entry count readable in constant time"

// lenMethodEntry is one method's report entry heading. The anchor is the
// source spelling of the declaration, which carries the receiver variable, and
// the heading carries the receiver type alone.
func lenMethodEntry(t *testing.T, src, anchor, heading string) string {
	t.Helper()
	return fmt.Sprintf("%s, line %d:", heading, lineOf(t, src, anchor))
}

// lenFunctionEntry is one plain function's report entry heading.
func lenFunctionEntry(t *testing.T, src, name string) string {
	t.Helper()
	return fmt.Sprintf("func %s, line %d:", name, lineOf(t, src, "func "+name+"("))
}

// TestPackageLenProofVersusIsolated covers the headline behavior: the package
// run settles the len and cap descriptor reads over the whole active directory,
// the isolated run keeps its assumption, and the constant budget passes only
// the settled bounds.
func TestPackageLenProofVersusIsolated(t *testing.T) {
	workspace(t, map[string]string{"heap.go": lenDescriptorSource, "counts.go": lenCountsSource})
	entries := []string{
		lenMethodEntry(t, lenDescriptorSource, "func (h *Heap) Len(", "func (*Heap) Len"),
		lenMethodEntry(t, lenDescriptorSource, "func (h *Heap) Size(", "func (*Heap) Size"),
		lenMethodEntry(t, lenDescriptorSource, "func (h *Heap) Empty(", "func (*Heap) Empty"),
		lenMethodEntry(t, lenDescriptorSource, "func (r *Page) IsPartial(", "func (*Page) IsPartial"),
		lenMethodEntry(t, lenDescriptorSource, "func (r *Page) Label(", "func (*Page) Label"),
		lenMethodEntry(t, lenDescriptorSource, "func (r *Page) Ready(", "func (*Page) Ready"),
		lenFunctionEntry(t, lenDescriptorSource, "Fit"),
	}

	out, _, code := execute(t, "analyze", "--package", "heap.go")
	if code != exitSuccess {
		t.Fatalf("exit %d, stderr %q", code, out)
	}
	flat := flatten(out)
	for _, entry := range entries {
		if !strings.Contains(flat, entry+" Θ(1)") || strings.Contains(flat, entry+" Θ(1) (conditional)") {
			t.Errorf("analyze --package: %q not established in %s", entry, out)
		}
	}

	out, _, code = execute(t, "analyze", "heap.go")
	if code != exitSuccess {
		t.Fatalf("exit %d", code)
	}
	if !strings.Contains(flatten(out), lenMethodEntry(t, lenDescriptorSource, "func (h *Heap) Len(", "func (*Heap) Len")+" Θ(1) (conditional)") {
		t.Errorf("isolated analyze lost the conditional bound: %s", out)
	}

	out, _, code = execute(t, "explain", "--package", "heap.go")
	if code != exitSuccess {
		t.Fatalf("exit %d", code)
	}
	if !strings.Contains(flatten(out), lenSettledClause) {
		t.Errorf("explain --package does not record the active set: %s", out)
	}
	if strings.Contains(flatten(out), "conditional on the predeclared built-in") {
		t.Errorf("explain --package keeps the shadow-conditional wording over a settled read: %s", out)
	}

	out, _, code = execute(t, "explain", "heap.go")
	if code != exitSuccess {
		t.Fatalf("exit %d", code)
	}
	flat = flatten(out)
	if !strings.Contains(flat, "conditional on") || !strings.Contains(flat, "another file of the same package") {
		t.Errorf("isolated explain lost the len assumption: %s", out)
	}

	if _, _, code = execute(t, "check", "--package", "--max-time="+budgetToken, "heap.go"); code != exitSuccess {
		t.Errorf("check --package exit %d, want %d", code, exitSuccess)
	}
	if _, _, code = execute(t, "check", "--max-time="+budgetToken, "heap.go"); code != checkInconclusive {
		t.Errorf("isolated check exit %d, want %d", code, checkInconclusive)
	}
}

// TestPackageMapLenStaysConditional covers the map read: the settled len
// evidence is recorded, but the entry-count assumption keeps the bound
// conditional and the constant budget inconclusive.
func TestPackageMapLenStaysConditional(t *testing.T) {
	workspace(t, map[string]string{"heap.go": lenDescriptorSource, "counts.go": lenCountsSource})
	count := lenMethodEntry(t, lenCountsSource, "func (r *Page) Count(", "func (*Page) Count")

	out, _, code := execute(t, "analyze", "--package", "counts.go")
	if code != exitSuccess {
		t.Fatalf("exit %d", code)
	}
	flat := flatten(out)
	if !strings.Contains(flat, count+" Θ(1) (conditional)") {
		t.Errorf("analyze --package: %q not conditional: %s", count, out)
	}
	if !strings.Contains(flat, lenMapCountAssumption) {
		t.Errorf("analyze --package lost the entry-count assumption: %s", out)
	}

	if _, _, code = execute(t, "check", "--package", "--max-time="+budgetToken, "counts.go"); code != checkInconclusive {
		t.Errorf("check --package exit %d, want %d", code, checkInconclusive)
	}
}

// TestPackageLenJSONEvidence verifies the settled bounds and their active-set
// evidence reach check --json, the map read keeps its entry-count assumption,
// and the isolated run keeps its assumption.
func TestPackageLenJSONEvidence(t *testing.T) {
	workspace(t, map[string]string{"heap.go": lenDescriptorSource, "counts.go": lenCountsSource})
	out, _, code := execute(t, "check", "--package", "--json", "--max-time="+budgetToken, "heap.go")
	if code != exitSuccess {
		t.Fatalf("exit %d\n%s", code, out)
	}
	doc := decodeCheckJSON(t, out)
	if doc.Mode != "package" || doc.Outcome != "pass" {
		t.Errorf("mode/outcome = %q/%q, want package/pass", doc.Mode, doc.Outcome)
	}
	byName := map[string]checkreport.Finding{}
	for _, finding := range doc.Findings {
		byName[finding.Name] = finding
	}
	for _, name := range []string{"func (*Heap) Len", "func (*Heap) Size", "func Fit", "func (*Page) Ready"} {
		finding := byName[name]
		if finding.Verdict != "within" || finding.Time.Certainty != "established" ||
			len(finding.Time.Assumptions) != 0 {
			t.Errorf("%s = %+v, want an established assumption-free bound", name, finding)
			continue
		}
		evidence := strings.Join(finding.Time.Evidence, " ")
		if !strings.Contains(evidence, lenSettledClause) {
			t.Errorf("%s evidence does not record the active set: %v", name, finding.Time.Evidence)
		}
	}
	if evidence := strings.Join(byName["func (*Heap) Size"].Time.Evidence, " "); !strings.Contains(evidence, "predeclared cap") {
		t.Errorf("Size evidence does not name the settled cap: %v", byName["func (*Heap) Size"].Time.Evidence)
	}
	if evidence := strings.Join(byName["func (*Heap) Len"].Time.Evidence, " "); !strings.Contains(evidence, "predeclared len") {
		t.Errorf("Len evidence does not name the settled len: %v", byName["func (*Heap) Len"].Time.Evidence)
	}

	out, _, code = execute(t, "check", "--package", "--json", "--max-time="+budgetToken, "counts.go")
	if code != checkInconclusive {
		t.Fatalf("exit %d, want %d\n%s", code, checkInconclusive, out)
	}
	doc = decodeCheckJSON(t, out)
	if len(doc.Findings) != 1 {
		t.Fatalf("findings = %+v, want one entry", doc.Findings)
	}
	count := doc.Findings[0]
	if count.Name != "func (*Page) Count" || count.Verdict != "inconclusive" ||
		count.Time.Certainty != "conditional" || !slices.Equal(count.Time.Assumptions, []string{lenMapCountAssumption}) {
		t.Errorf("Count = %+v, want a conditional bound keeping the entry-count assumption", count)
	}
	if evidence := strings.Join(count.Time.Evidence, " "); !strings.Contains(evidence, lenSettledClause) {
		t.Errorf("Count evidence does not record the active set: %v", count.Time.Evidence)
	}

	out, _, code = execute(t, "check", "--json", "--max-time="+budgetToken, "heap.go")
	if code != checkInconclusive {
		t.Fatalf("isolated exit %d, want %d", code, checkInconclusive)
	}
	doc = decodeCheckJSON(t, out)
	isolated := map[string]checkreport.Finding{}
	for _, finding := range doc.Findings {
		isolated[finding.Name] = finding
	}
	length := isolated["func (*Heap) Len"]
	if length.Time.Certainty != "conditional" || length.Verdict != "inconclusive" {
		t.Fatalf("isolated Len = %+v, want a conditional inconclusive bound", length)
	}
	kept := false
	for _, assumption := range length.Time.Assumptions {
		if strings.Contains(assumption, "another file of the same package") {
			kept = true
		}
	}
	if !kept {
		t.Errorf("the isolated JSON report lost the len assumption: %+v", length)
	}
}

// TestPackageLenBindingRefusals covers the len name guard: a package-level
// function named len, whose unproved work the checker resolves the references
// to, and an import aliased len each refuse the len settlement. The capacity
// read and the nil proofs keep settling, because a binding of one name never
// refuses the settlement of another.
func TestPackageLenBindingRefusals(t *testing.T) {
	for _, tc := range []struct {
		name    string
		sibling string
		// lost reports that the len declarations lose their bound entirely,
		// because the checker resolves their references to the binding.
		lost bool
	}{
		{
			name:    "a package-level len function",
			sibling: "package p\n\nfunc len(xs any) int\n",
			lost:    true,
		},
		{
			name:    "an import aliased len",
			sibling: "package p\n\nimport len \"strings\"\n\nfunc Alias() int { return 1 }\n",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			workspace(t, map[string]string{"heap.go": lenDescriptorSource, "shadow.go": tc.sibling})
			out, _, code := execute(t, "analyze", "--package", "heap.go")
			if code != exitSuccess {
				t.Fatalf("exit %d", code)
			}
			flat := flatten(out)
			length := lenMethodEntry(t, lenDescriptorSource, "func (h *Heap) Len(", "func (*Heap) Len")
			size := lenMethodEntry(t, lenDescriptorSource, "func (h *Heap) Size(", "func (*Heap) Size")
			ready := lenMethodEntry(t, lenDescriptorSource, "func (r *Page) Ready(", "func (*Page) Ready")
			if tc.lost {
				if !strings.Contains(flat, length+" unknown") {
					t.Errorf("analyze --package: %q not unknown beside the len function: %s", length, out)
				}
			} else if !strings.Contains(flat, length+" Θ(1) (conditional)") {
				t.Errorf("analyze --package: %q not conditional beside the aliased import: %s", length, out)
			}
			if !strings.Contains(flat, size+" Θ(1)") || strings.Contains(flat, size+" Θ(1) (conditional)") {
				t.Errorf("analyze --package: %q not established beside the len binding: %s", size, out)
			}
			if !strings.Contains(flat, ready+" Θ(1)") || strings.Contains(flat, ready+" Θ(1) (conditional)") {
				t.Errorf("analyze --package: %q not established beside the len binding: %s", ready, out)
			}
		})
	}
}

// TestPackageLocalCapBindingRefuses covers the local cap shadow: a context
// file that binds cap locally keeps the capacity read conditional, while the
// len reads and the nil proofs keep settling.
func TestPackageLocalCapBindingRefuses(t *testing.T) {
	workspace(t, map[string]string{
		"heap.go":  lenDescriptorSource,
		"local.go": "package p\n\nfunc Uses(xs []int) int {\n\tcap := 1\n\t_ = cap\n\treturn 0\n}\n",
	})
	out, _, code := execute(t, "analyze", "--package", "heap.go")
	if code != exitSuccess {
		t.Fatalf("exit %d", code)
	}
	flat := flatten(out)
	size := lenMethodEntry(t, lenDescriptorSource, "func (h *Heap) Size(", "func (*Heap) Size")
	length := lenMethodEntry(t, lenDescriptorSource, "func (h *Heap) Len(", "func (*Heap) Len")
	if !strings.Contains(flat, size+" Θ(1) (conditional)") {
		t.Errorf("analyze --package: %q not conditional beside the local cap binding: %s", size, out)
	}
	if !strings.Contains(flat, length+" Θ(1)") || strings.Contains(flat, length+" Θ(1) (conditional)") {
		t.Errorf("analyze --package: %q not established beside the local cap binding: %s", length, out)
	}
}

// TestPackageGeneratedLenSibling keeps a generated sibling as context: its
// struct fields and methods keep the names len and cap without binding them
// for value references, so the descriptor reads still settle.
func TestPackageGeneratedLenSibling(t *testing.T) {
	workspace(t, map[string]string{
		"heap.go": lenDescriptorSource,
		"gen.go": "// Code generated by tool. DO NOT EDIT.\n\npackage p\n\n" +
			"type Generated struct{ len int }\n\nfunc (g *Generated) Len() int { return g.len }\n\n" +
			"func (g *Generated) cap() int { return g.len }\n",
	})
	out, _, code := execute(t, "analyze", "--package", "heap.go")
	if code != exitSuccess {
		t.Fatalf("exit %d", code)
	}
	flat := flatten(out)
	for _, entry := range []string{
		lenMethodEntry(t, lenDescriptorSource, "func (h *Heap) Len(", "func (*Heap) Len"),
		lenMethodEntry(t, lenDescriptorSource, "func (h *Heap) Size(", "func (*Heap) Size"),
		lenMethodEntry(t, lenDescriptorSource, "func (r *Page) IsPartial(", "func (*Page) IsPartial"),
		lenMethodEntry(t, lenDescriptorSource, "func (r *Page) Ready(", "func (*Page) Ready"),
	} {
		if !strings.Contains(flat, entry+" Θ(1)") || strings.Contains(flat, entry+" Θ(1) (conditional)") {
			t.Errorf("analyze --package: %q not established beside the generated sibling: %s", entry, out)
		}
	}
}

// TestPackageLenInvalidContext covers the refusal the type gap imposes: a
// sibling with a type error clouds the whole checked set, so nothing settles,
// the nil proof keeps its assumption and the constant budget stays
// inconclusive.
func TestPackageLenInvalidContext(t *testing.T) {
	workspace(t, map[string]string{"heap.go": lenDescriptorSource, "gap.go": "package p\n\nvar Bad = missing\n"})
	out, _, code := execute(t, "analyze", "--package", "heap.go")
	if code != exitSuccess {
		t.Fatalf("exit %d", code)
	}
	flat := flatten(out)
	for _, entry := range []string{
		lenMethodEntry(t, lenDescriptorSource, "func (h *Heap) Len(", "func (*Heap) Len"),
		lenMethodEntry(t, lenDescriptorSource, "func (r *Page) Ready(", "func (*Page) Ready"),
	} {
		if !strings.Contains(flat, entry+" Θ(1) (conditional)") {
			t.Errorf("analyze --package: %q not conditional beside the type gap: %s", entry, out)
		}
	}
	if _, _, code = execute(t, "check", "--package", "--max-time="+budgetToken, "heap.go"); code != checkInconclusive {
		t.Errorf("check --package exit %d, want %d", code, checkInconclusive)
	}
}
