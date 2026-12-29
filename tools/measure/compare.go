package main

import (
	"fmt"
	"reflect"
	"strings"
)

// boundClass is the strength one rendered value states.
type boundClass int

const (
	// classAbsent is a row the run did not report at all, which is how a storage
	// measure a declaration does not carry reads.
	classAbsent boundClass = iota
	classUnknown
	classEstablished
	classConditional
	// classCases is a search, which names its two cases and states no single bound.
	classCases
)

// classOf states what one rendered value claims.
func classOf(value string) boundClass {
	switch {
	case value == "":
		return classAbsent
	case value == "unknown":
		return classUnknown
	case caseHeadings[value]:
		return classCases
	case strings.HasSuffix(value, " (conditional)"):
		return classConditional
	default:
		return classEstablished
	}
}

// proved reports whether one rendered value states a bound the analysis proved.
func proved(class boundClass) bool {
	return class == classEstablished || class == classConditional
}

// movementKey names one counted movement: the population a record belongs to and
// the direction it moved in.
type movementKey struct {
	Domain   string
	Movement string
}

// gross holds how many records of one population newly supported a bound and how
// many lost one.
type gross struct{ gained, lost int }

// strengthOf names what class of claim one rendered value makes, in the words the
// report counts movements in.
func strengthOf(class boundClass) string {
	switch class {
	case classAbsent:
		return "absent"
	case classUnknown:
		return "unknown"
	case classCases:
		// A search states two cases and no single bound, so it is named what it is
		// rather than folded into "unknown".
		return "no single bound"
	case classConditional:
		return "conditional"
	default:
		return "established"
	}
}

// directionOf names the movement between two rendered bounds. It never nets: two
// directions that cancel are two movements, and a bound that changed within one
// class is stated as the change it is.
func directionOf(before, after string) string {
	if before == after {
		return ""
	}
	was, now := classOf(before), classOf(after)
	if was == now {
		return "bound changed"
	}
	return strengthOf(was) + " to " + strengthOf(now)
}

// storageMovementOf names the movement of one storage measure, which a proof may
// legitimately start or stop stating. A reported measure never states an empty
// bound, so an empty value is the row the run did not report.
func storageMovementOf(before, after string) string {
	switch {
	case before == "" && after == "":
		return ""
	case before == "":
		return "gained"
	case after == "":
		return "lost"
	default:
		return directionOf(before, after)
	}
}

// supportMovement states whether one record's rendered bound moved into or out of
// a bound the analysis proved. A case heading states no single bound, so it counts
// as no proof on either side.
func supportMovement(before, after string) (gained, lost bool) {
	was, now := proved(classOf(before)), proved(classOf(after))
	return !was && now, was && !now
}

// verdictMovementOf names a budget verdict that moved. It is counted apart from
// the bound, because a verdict compares a bound against a budget and can move
// without the bound moving at all.
func verdictMovementOf(before, after string) string {
	if before == "" || after == "" || before == after {
		return ""
	}
	return before + " to " + after
}

// timeMovementOf names a reported time that changed under a bound that stands
// still. The rendered bound cannot show it: a declaration keeps the same
// expression while its assumptions, dimensions or evidence are restated. Only a
// supported declaration is read, because an unsupported time states nothing.
func timeMovementOf(was, now record) string {
	if was.Bound != now.Bound || !proved(classOf(now.Bound)) || reflect.DeepEqual(was.Time, now.Time) {
		return ""
	}
	return "reported time changed"
}

// sameKeys refuses a comparison whose two sides do not describe the same set. The
// keys carry separators a reader cannot see, so a refusal states the shape of the
// difference rather than quoting one.
func sameKeys(before, after map[string]record) error {
	if len(before) != len(after) {
		return fmt.Errorf("the two revisions describe %d and %d records, so they did not measure the same input",
			len(before), len(after))
	}
	only := 0
	for key := range before {
		if _, ok := after[key]; !ok {
			only++
		}
	}
	if only > 0 {
		return fmt.Errorf("%d record(s) are measured by one revision only, so the two did not measure the same input", only)
	}
	return nil
}

// storageCount states how many declarations of one side carry storage evidence
// and how many rows each measure has. The measures are counted apart from one
// another and never as one figure, because a total would let a gained additional
// row stand beside a lost output row and read as no change.
func storageCount(decls map[string]record) (declarations int, rows map[string]int) {
	rows = map[string]int{}
	for _, declaration := range decls {
		if len(declaration.Space) == 0 {
			continue
		}
		declarations++
		for measure := range declaration.Space {
			rows[measure]++
		}
	}
	return declarations, rows
}
