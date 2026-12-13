package preview

import (
	"bytes"
	"sort"
	"strconv"
)

// Matching is layered, because the files these previews will describe are Go
// sources: long runs of unchanged code around a few inserted or removed
// annotations, with lines that repeat constantly — braces, blank lines, closing
// brackets.
//
//  1. The common prefix and suffix of the two versions are matched directly. An
//     insertion or removal in the middle of a file therefore costs a linear scan
//     and leaves the rest of the file as context.
//  2. A differing core small enough for a full longest-common-subsequence table
//     is matched exactly, which keeps replacements readable.
//  3. A larger core is split at runs of lines that occur exactly once on both
//     sides, the patience rule, starting from runs of several lines and halving
//     the run length at every level. A run repeated on either side is never an
//     anchor, so a repeated brace is not offered as one, while a run of a few
//     lines is usually distinctive even in code that repeats constantly. Each
//     gap is matched by the rules above.
//  4. A gap that is still too large — a core with no distinctive run at all, or a
//     diff whose table budget is spent — is matched greedily: every line is
//     paired with the earliest unused equal line. That is valid but can pair a
//     line with an earlier copy of itself, so on such an input the hunks can be
//     much larger than an exact match would need. It is the last resort, and it
//     keeps the work bounded when it is reached.
//
// Three limits bound the work and the memory on large inputs: a table is used
// only up to a fixed number of entries, the entries one diff may spend in total
// are capped, and recursion into anchored gaps is capped as well. Within those
// limits the cost is the line scanning, the hashing and the byte comparisons the
// layers do, plus an O(n log n) selection for the anchors and for the greedy
// pairing; no layer compares every line against every other line.
//
// Every layer produces a valid edit script; none of them promises a shortest
// one.

const (
	// maxTableCells bounds one longest-common-subsequence table, counting every
	// entry it allocates.
	maxTableCells = 1 << 18
	// maxMatchCells bounds the table entries one diff may spend in total.
	maxMatchCells = 1 << 21
	// maxAnchorDepth bounds recursion into anchored gaps.
	maxAnchorDepth = 64
	// initialAnchorWidth is the length of the first runs of lines offered as
	// anchors; it halves at each level down to single lines.
	initialAnchorWidth = 8
)

// edit is one step of an edit script.
type edit uint8

const (
	editKeep edit = iota
	editDelete
	editInsert
)

// hunk is one region of a diff: a range of a script rendered with context, plus
// the line ranges it covers.
type hunk struct {
	script     []edit
	begin, end int
	// oldBegin and newBegin are the zero-based line offsets the hunk starts at.
	oldBegin, newBegin int
	oldCount, newCount int
	oldStart, newStart int
}

// diff returns the edit script that turns before into after.
func diff(before, after [][]byte) []edit {
	d := differ{cells: maxMatchCells}
	return orderChanges(d.script(before, after, 0, initialAnchorWidth))
}

type differ struct {
	cells int
}

// script matches a against b and returns keeps, deletes and inserts in order.
// width is the length of the runs of lines offered as anchors at this level.
func (d *differ) script(a, b [][]byte, depth, width int) []edit {
	switch {
	case len(a) == 0:
		return inserts(len(b))
	case len(b) == 0:
		return deletes(len(a))
	}

	// Match the common head and tail first: this is what keeps an insertion or a
	// removal inside a large file linear.
	prefix := commonPrefix(a, b)
	suffix := commonSuffix(a[prefix:], b[prefix:])
	head, tail := keeps(prefix), keeps(suffix)
	core, other := a[prefix:len(a)-suffix], b[prefix:len(b)-suffix]
	if len(core) == 0 || len(other) == 0 {
		return concat(head, changes(core, other), tail)
	}

	if cells := tableCells(len(core), len(other)); cells <= maxTableCells && cells <= d.cells {
		d.cells -= cells
		return concat(head, table(core, other), tail)
	}
	if width > min(len(core), len(other)) {
		width = min(len(core), len(other))
	}
	if matches := uniqueRuns(core, other, width); len(matches) > 0 && depth < maxAnchorDepth {
		return d.anchored(head, tail, core, other, matches, width, depth)
	}
	return concat(head, greedy(core, other), tail)
}

// tableCells returns the number of entries a longest-common-subsequence table
// for sides of n and m lines allocates, including the extra row and column the
// recurrence reads past the last line of each side, so the count is what the
// table really costs.
//
// The product is guarded: int is 32 bits on some platforms, where 65,536 times
// 65,536 would wrap to zero and hand an unbounded table past both caps. An
// oversized count is reported as maxInt instead, which no budget accepts.
func tableCells(n, m int) int {
	const maxInt = int(^uint(0) >> 1)
	if n > maxInt/(m+1)-1 {
		return maxInt
	}
	return (n + 1) * (m + 1)
}

// table matches core against other with a full longest-common-subsequence table.
// The caller has already established that the table fits the budget.
func table(core, other [][]byte) []edit {
	n, m := len(core), len(other)
	width := m + 1
	// length[i*width+j] is the length of the longest common subsequence of
	// core[i:] and other[j:].
	length := make([]int32, tableCells(n, m))
	for i := n - 1; i >= 0; i-- {
		for j := m - 1; j >= 0; j-- {
			if bytes.Equal(core[i], other[j]) {
				length[i*width+j] = length[(i+1)*width+j+1] + 1
				continue
			}
			down, right := length[(i+1)*width+j], length[i*width+j+1]
			if down >= right {
				length[i*width+j] = down
			} else {
				length[i*width+j] = right
			}
		}
	}

	script := make([]edit, 0, n+m)
	i, j := 0, 0
	for i < n && j < m {
		if bytes.Equal(core[i], other[j]) {
			script = append(script, editKeep)
			i, j = i+1, j+1
			continue
		}
		for i < n && j < m && !bytes.Equal(core[i], other[j]) {
			if length[(i+1)*width+j] >= length[i*width+j+1] {
				script = append(script, editDelete)
				i++
			} else {
				script = append(script, editInsert)
				j++
			}
		}
	}
	return append(append(script, deletes(n-i)...), inserts(m-j)...)
}

// anchored splits core and other at the matched runs and matches the gaps
// between them. from and to are already the first lines the previous match did
// not consume, so an anchor reaching back into them would overlap that match and
// is skipped; an anchor at or past them is always usable, including the first one
// at the very start of the input. Dropping an anchor is always safe, so the gaps
// stay well formed whichever runs are refused.
func (d *differ) anchored(head, tail []edit, core, other [][]byte, matches []match, width, depth int) []edit {
	script := head
	from, to := 0, 0
	next := width / 2
	if next < 1 {
		next = 1
	}
	for _, m := range matches {
		if m.a < from || m.b < to {
			continue
		}
		script = append(script, d.script(core[from:m.a], other[to:m.b], depth+1, next)...)
		script = append(script, keeps(width)...)
		from, to = m.a+width, m.b+width
	}
	script = append(script, d.script(core[from:], other[to:], depth+1, next)...)
	return append(script, tail...)
}

// greedy pairs each line of other with the earliest unused equal line of core and
// deletes what is left. The pairing is monotone in both inputs, so the script is
// valid, but it is not an optimal match.
func greedy(core, other [][]byte) []edit {
	positions := make(map[uint64][]int, len(core))
	for i, line := range core {
		h := hashLine(line)
		positions[h] = append(positions[h], i)
	}

	script := make([]edit, 0, len(core)+len(other))
	next := 0
	for _, line := range other {
		hits := positions[hashLine(line)]
		i := sort.SearchInts(hits, next)
		if i == len(hits) || !bytes.Equal(core[hits[i]], line) {
			script = append(script, editInsert)
			continue
		}
		script = append(script, deletes(hits[i]-next)...)
		script = append(script, editKeep)
		next = hits[i] + 1
	}
	return append(script, deletes(len(core)-next)...)
}

// match is a run of lines found at the same place in both inputs.
type match struct{ a, b int }

// uniqueRuns returns the patience anchors of core and other: the runs of width
// lines that occur exactly once on each side, in order of other, restricted to
// the longest strictly increasing run of core offsets so that anchors never
// cross. A run that occurs more than once on either side is refused, so it can
// never pull a match away from another position. A width of one is the familiar
// patience rule on single lines.
func uniqueRuns(core, other [][]byte, width int) []match {
	onlyInCore := runsUsedOnce(core, width)
	onlyInOther := runsUsedOnce(other, width)

	var candidates []match
	for j := 0; j+width <= len(other); j++ {
		h := hashRun(other, j, width)
		b, seen := onlyInOther[h]
		if !seen || b < 0 {
			continue
		}
		i, ok := onlyInCore[h]
		if !ok || i < 0 || !sameRun(core, i, other, j, width) {
			continue
		}
		candidates = append(candidates, match{a: i, b: j})
	}
	return increasing(candidates)
}

// runsUsedOnce indexes the runs of width lines that occur exactly once in lines,
// mapping each such hash to its offset. A hash seen twice is mapped to a negative
// offset, so a run of any side can be refused by one lookup.
func runsUsedOnce(lines [][]byte, width int) map[uint64]int {
	only := make(map[uint64]int, len(lines))
	for i := 0; i+width <= len(lines); i++ {
		h := hashRun(lines, i, width)
		if _, seen := only[h]; seen {
			only[h] = -1
			continue
		}
		only[h] = i
	}
	return only
}

// increasing returns the longest strictly increasing subsequence of the
// candidates' offsets in core, by patience sorting: each candidate is placed on
// the leftmost pile whose top is not smaller, its predecessor is the last card of
// the pile to its left, and the answer is the chain of predecessors of the last
// card of the last pile.
func increasing(candidates []match) []match {
	type pile struct{ top, last int }

	var piles []pile
	previous := make([]int, len(candidates))
	for i, c := range candidates {
		at := sort.Search(len(piles), func(k int) bool { return piles[k].top >= c.a })
		if at == len(piles) {
			piles = append(piles, pile{top: c.a, last: i})
		} else {
			piles[at].top, piles[at].last = c.a, i
		}
		if at > 0 {
			previous[i] = piles[at-1].last
			continue
		}
		previous[i] = -1
	}
	if len(piles) == 0 {
		return nil
	}

	reversed := make([]match, 0, len(piles))
	for i := piles[len(piles)-1].last; i >= 0; i = previous[i] {
		reversed = append(reversed, candidates[i])
	}
	for left, right := 0, len(reversed)-1; left < right; left, right = left+1, right-1 {
		reversed[left], reversed[right] = reversed[right], reversed[left]
	}
	return reversed
}

// orderChanges rewrites every run of changes so its deletions precede its
// additions. A run is bounded by unchanged lines on both sides, so the order
// inside it does not change what the patch does, and deletions first is the
// convention a patch reader expects.
func orderChanges(script []edit) []edit {
	out := make([]edit, 0, len(script))
	for i := 0; i < len(script); {
		if script[i] == editKeep {
			out = append(out, editKeep)
			i++
			continue
		}
		removed, added := 0, 0
		for ; i < len(script) && script[i] != editKeep; i++ {
			if script[i] == editDelete {
				removed++
			} else {
				added++
			}
		}
		out = append(out, deletes(removed)...)
		out = append(out, inserts(added)...)
	}
	return out
}

// hunksFor groups the changes of a script into hunks with context, merging
// hunks whose context windows touch or overlap.
func hunksFor(script []edit) []hunk {
	oldPos, newPos := make([]int, len(script)+1), make([]int, len(script)+1)
	for i, e := range script {
		oldPos[i+1], newPos[i+1] = oldPos[i], newPos[i]
		if e != editInsert {
			oldPos[i+1]++
		}
		if e != editDelete {
			newPos[i+1]++
		}
	}

	// Collect the maximal runs of changes, then merge runs whose unchanged lines
	// between them are no more than the context shown on both sides.
	var merged [][2]int
	for i := 0; i < len(script); {
		if script[i] == editKeep {
			i++
			continue
		}
		begin := i
		for i < len(script) && script[i] != editKeep {
			i++
		}
		if n := len(merged); n > 0 && begin-merged[n-1][1] <= 2*contextLines {
			merged[n-1][1] = i
			continue
		}
		merged = append(merged, [2]int{begin, i})
	}

	hunks := make([]hunk, 0, len(merged))
	for _, run := range merged {
		h := hunk{script: script, begin: run[0], end: run[1]}
		h.begin -= contextLines
		if h.begin < 0 {
			h.begin = 0
		}
		h.end += contextLines
		if h.end > len(script) {
			h.end = len(script)
		}
		h.oldBegin, h.newBegin = oldPos[h.begin], newPos[h.begin]
		h.oldCount = oldPos[h.end] - h.oldBegin
		h.newCount = newPos[h.end] - h.newBegin
		h.oldStart = startLine(h.oldBegin, h.oldCount)
		h.newStart = startLine(h.newBegin, h.newCount)
		hunks = append(hunks, h)
	}
	return hunks
}

// startLine converts a zero-based line offset into a unified diff line number,
// where an empty range names the line before it, or zero at the start of file.
func startLine(offset, count int) int {
	if count == 0 {
		return offset
	}
	return offset + 1
}

// render writes the hunk header and its lines.
func (h hunk) render(out []byte, before, after [][]byte) []byte {
	out = append(out, "@@ -"...)
	out = appendCount(out, h.oldStart, h.oldCount)
	out = append(out, ' ', '+')
	out = appendCount(out, h.newStart, h.newCount)
	out = append(out, ' ', '@', '@', '\n')

	oldLine, newLine := h.oldBegin, h.newBegin
	for _, e := range h.script[h.begin:h.end] {
		switch e {
		case editKeep:
			out = appendLine(out, ' ', before[oldLine])
			oldLine, newLine = oldLine+1, newLine+1
		case editDelete:
			out = appendLine(out, '-', before[oldLine])
			oldLine++
		case editInsert:
			out = appendLine(out, '+', after[newLine])
			newLine++
		}
	}
	return out
}

// appendLine writes one displayed line: its marker, the line's own bytes
// including its terminator, and the marker for a line that has none.
func appendLine(out []byte, marker byte, line []byte) []byte {
	out = append(out, marker)
	out = append(out, line...)
	if line[len(line)-1] != '\n' {
		out = append(out, '\n')
		out = append(out, noNewlineMarker...)
		out = append(out, '\n')
	}
	return out
}

// appendCount writes a range's start and count, leaving out the count of one,
// which the convention omits.
func appendCount(out []byte, start, count int) []byte {
	out = strconv.AppendInt(out, int64(start), 10)
	if count == 1 {
		return out
	}
	return strconv.AppendInt(append(out, ','), int64(count), 10)
}

// commonPrefix counts the leading lines the two inputs share.
func commonPrefix(a, b [][]byte) int {
	n := min(len(a), len(b))
	i := 0
	for i < n && bytes.Equal(a[i], b[i]) {
		i++
	}
	return i
}

// commonSuffix counts the trailing lines the two inputs share.
func commonSuffix(a, b [][]byte) int {
	n := min(len(a), len(b))
	i := 0
	for i < n && bytes.Equal(a[len(a)-1-i], b[len(b)-1-i]) {
		i++
	}
	return i
}

// keeps, deletes and inserts build a run of one kind of edit.
func keeps(n int) []edit { return repeats(editKeep, n) }

func deletes(n int) []edit { return repeats(editDelete, n) }

func inserts(n int) []edit { return repeats(editInsert, n) }

func repeats(e edit, n int) []edit {
	if n <= 0 {
		return nil
	}
	out := make([]edit, n)
	for i := range out {
		out[i] = e
	}
	return out
}

// changes builds the run that replaces core with other, which after trimming is
// always a pure deletion or a pure insertion.
func changes(core, other [][]byte) []edit {
	return concat(deletes(len(core)), inserts(len(other)))
}

func concat(parts ...[]edit) []edit {
	n := 0
	for _, p := range parts {
		n += len(p)
	}
	out := make([]edit, 0, n)
	for _, p := range parts {
		out = append(out, p...)
	}
	return out
}

const (
	fnvOffset = 14695981039346656037
	fnvPrime  = 1099511628211
)

// hashLine hashes one line so repeated lines can be grouped by a map key.
func hashLine(line []byte) uint64 { return foldHash(fnvOffset, line) }

// hashRun hashes the width lines starting at at, so runs that occur once on each
// side can be grouped by a map key.
func hashRun(lines [][]byte, at, width int) uint64 {
	h := uint64(fnvOffset)
	for _, line := range lines[at : at+width] {
		h = foldHash(h, line)
	}
	return h
}

// A hash collision can only cost an anchor or a greedy match, never correctness:
// every use of a hash is checked against the bytes it stood for.
func foldHash(h uint64, line []byte) uint64 {
	for _, c := range line {
		h = (h ^ uint64(c)) * fnvPrime
	}
	return h
}

// sameRun reports whether the runs starting at at and bt hold the same bytes.
func sameRun(a [][]byte, at int, b [][]byte, bt, width int) bool {
	for i := 0; i < width; i++ {
		if !bytes.Equal(a[at+i], b[bt+i]) {
			return false
		}
	}
	return true
}
