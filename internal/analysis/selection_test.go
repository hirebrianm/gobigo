package analysis_test

import "testing"

const selectionSource = `package demo

func Order(data []int) {
	for pass := 0; pass < len(data); pass++ {
		chosen := pass
		for k := pass + 1; k < len(data); k++ {
			if data[k] < data[chosen] {
				chosen = k
			}
		}
		data[pass], data[chosen] = data[chosen], data[pass]
	}
}
`

const selectionCached = `package demo

func Order(data []int) []int {
	width := len(data)
	for pass := 0; pass < width; pass++ {
		chosen := pass
		for k := pass + 1; k < width; k++ {
			if data[k] > data[chosen] {
				chosen = k
			}
		}
		data[pass], data[chosen] = data[chosen], data[pass]
	}
	return data
}
`

func TestSelectionPasses(t *testing.T) {
	requireSortBounds(t, selectionSource, "n", "selection")
	requireSortBounds(t, selectionCached, "width", "selection")
}

func TestSelectionRefusals(t *testing.T) {
	for _, tc := range []struct{ before, after string }{
		{"chosen := pass", "chosen := pass+1"},
		{"chosen := pass", "chosen := 0"},
		{"chosen := pass", "chosen := pass;break"},
		{"k := pass + 1", "k := chosen + 1"},
		{"k := pass + 1", "k := pass + 2"},
		{"k < len(data)", "k < cap(data)"},
		{"k < len(data)", "k < pass"},
		{"k < len(data)", "k < len(data)+1"},
		{"k < len(data)", "k <= len(data)"},
		{"k++", "chosen++"},
		{"k++", "k--"},
		{"if data", "if println(k);data"},
		{"if data[k]", "if data[pass]"},
		{"< data[chosen]", "< data[pass]"},
		{"< data[chosen]", "== data[chosen]"},
		{"chosen = k", "pass = k"},
		{"chosen = k", "chosen = pass"},
		{"chosen = k", "chosen = k+1"},
		{"chosen = k", "chosen += k"},
		{"chosen = k", "chosen = k;break"},
		{"data[pass], data[chosen] =", "data[pass+1], data[chosen] ="},
		{"data[pass], data[chosen] =", "data[pass], data[pass] ="},
		{"= data[chosen], data[pass]", "= data[pass], data[pass]"},
		{"= data[chosen], data[pass]", "= data[chosen], data[chosen]"},
		{"= data[chosen], data[pass]", "= data[chosen], data[pass];pass++"},
	} {
		t.Run(tc.after, func(t *testing.T) { requireUnknownSort(t, selectionSource, tc.before, tc.after) })
	}
	requireUnknownSort(t, selectionCached, "k < width", "k < len(data)")
	requireUnknownSort(t, selectionCached, "return data", "return data[:]")
}
