package checkreport

import (
	"fmt"
	"go/ast"
	"slices"
	"strings"

	"github.com/hirebrianm/gobigo/internal/analysis"
	"github.com/hirebrianm/gobigo/internal/complexityqa"
)

// This file scores the tight growth of one declaration pair. It reads three
// things and nothing else: the standing [index] states for each report entry, the
// typed bound [boundOf] recovers from that entry, and the source declaration the
// reviewer pairs with it. The validated dimension forms, the byte-length,
// slice-length and integer-unit definitions, check correspondence between a
// bound's sizes and the parameters their sources declare; no rank ever comes from
// those forms, and no expression, rendered symbol, reason prose, display name or
// budget verdict takes part in a direction. Budget transitions and evidence a
// report lost or gained stay with Compare and CompareProtected, which own them.

// The three directions the trial scores, each stating how the later report's tight
// growth stands against the earlier one's for work the reviewer tied together.
const (
	// GrowthEquivalent states the two sides grow at one tight rate.
	GrowthEquivalent = "equivalent"
	// GrowthIncreased states the later side grows strictly faster.
	GrowthIncreased = "increased"
	// GrowthReduced states the later side grows strictly slower.
	GrowthReduced = "reduced"
)

// growthOrder ranks each class by the order of the inclusive expression it states
// over one common size, setup kept: Θ(1) below Θ(1 + log₂ N) below Θ(1 + n). The
// two-size classes sit at the rank the common size gives them, because reading
// every size as one n turns the sum 1 + n + m into 1 + 2n and the product
// 1 + n·(m + 1) into 1 + n + n². A triangular bound is absent because the analyzer
// states that class only conditionally, so the established gate refuses one before
// any rank is reached. No rank comes from an enum ordinal or a rendered expression.
var growthOrder = map[analysis.Growth]int{
	analysis.GrowthConstant:         1,
	analysis.GrowthLogarithmic:      2,
	analysis.GrowthLinear:           3,
	analysis.GrowthSequentialRanges: 3,
	analysis.GrowthNestedRanges:     4,
}

// twoSized lists the classes whose two sizes are independent until the stated
// domain ties them together: over independent inputs a product and a sum are not
// ordered, so neither carries a rank until the domain puts one on them.
var twoSized = map[analysis.Growth]bool{
	analysis.GrowthSequentialRanges: true,
	analysis.GrowthNestedRanges:     true,
}

// sideNames names the two sides of a pair in every reason this package states.
var sideNames = [...]string{"before", "after"}

// GrowthSide is one declaration the trial scores: the entry a report carries by
// its file and receiver-qualified name, and the source declaration the reviewer
// pairs with that entry.
//
// A report carries no signature, so no document can state a parameter. The source
// is what does: the formals it declares, in order, are the only thing a charged
// position can denote, and the size a bound states for an input has to name the
// parameter the source declares there.
//
// Pairing a declaration with its entry stays the reviewer's statement, and this
// package does not solve it further: an entry names the file and name it was
// measured under, but a report carries no signature, so it cannot attest what the
// source at that name declares. Resolving arbitrary files would be a second source
// of truth rather than evidence. What is checked is everything the pairing has to
// survive: the entry names the declaration the source declares, that declaration
// is the one its own file holds under that name, and it is a form this trial reads.
type GrowthSide struct {
	// File and Name are the identity the shared index matches the entry on.
	File string
	Name string
	// Source is the parsed file declaring Decl, the source the check read.
	Source *ast.File
	// Decl is the declaration inside Source that the entry names.
	Decl *ast.FuncDecl
}

// GrowthMatch ties one declaration on each side to the parameter positions the two
// charge, listed in the order each bound states its sizes.
//
// Which input the work is measured over is the reviewer's, because a report does
// not carry it. Everything else about an input is read, never stated: its name and
// its type come from the two sources and the size it denotes from the two bounds.
type GrowthMatch struct {
	// Before and After are the one declaration scored on each side.
	Before GrowthSide
	After  GrowthSide
	// Positions are the ordered parameter positions the two charge.
	Positions []int
}

// GrowthReview is the reviewer's premise for one scored pair. It is a positive
// statement the caller makes, never something this package derives: v1 carries no
// task, no source provenance, no termination argument and no execution case, so
// nothing in two reports can establish that the two declarations are the same
// work. The zero GrowthReview licenses nothing, and every premise has to be
// stated for the two actual sources analyzed together.
type GrowthReview struct {
	// SameTask states the two declarations do the same task, so their costs are
	// one cost measured twice.
	SameTask bool
	// Completes states both declarations reach a normal return on the inputs
	// compared, so neither side's cost hides an early exit.
	Completes bool
	// SameModel states both sides were measured under one cost model, so a unit on
	// one side is the same unit on the other. The two reports' modes are an
	// observable this premise cannot override.
	SameModel bool
	// FittingArithmetic states every operation the two perform succeeds and its
	// arithmetic fits the machine integers, so no side's cost hides a widening or
	// a trap.
	FittingArithmetic bool
	// DomainStated states the input domain the reviewer tied to these two sources,
	// with every charged size unbounded.
	DomainStated bool
	// EqualLengths states that within the domain every size the match charges
	// denotes one common size. When it is false the inputs are independent and the
	// two-size classes stay unordered, which is the abstention an unrestricted
	// comparison has to keep.
	EqualLengths bool
	// Match is the declaration pair and the positions they charge.
	Match GrowthMatch
}

// GrowthComparison is the scored result of one review. Direction is empty exactly
// when Reason states what the evidence does not settle, so a run never carries a
// direction and a refusal together, and never carries a direction it cannot name.
type GrowthComparison struct {
	// Direction is one of GrowthEquivalent, GrowthIncreased or GrowthReduced, and
	// is empty when nothing was scored.
	Direction string
	// Reason states why nothing was scored, and is empty when a direction follows.
	Reason string
}

// CompareGrowth scores the tight growth of one declaration pair under one
// reviewer premise. It returns an error only for a report that is not a valid
// gobigo.check/v1 report; every other refusal is a GrowthComparison with no
// Direction and a Reason naming what the evidence leaves open.
//
// What is checked is everything the reports and the sources carry: the schema,
// the standing of each named entry, one mode for both sides, an established tight
// bound with no outstanding assumption, a report that reads exactly the one file
// whose source is paired with it, and that every size a bound states is bound to
// the parameter its own source declares at the position the match charges. What is
// not checked cannot be: the reviewer's premises are about the two sources as work.
// Restricting the forms is preferred over inventing a fact for a form this trial
// does not read.
func CompareGrowth(before, after Report, review GrowthReview) (GrowthComparison, error) {
	reports := [...]Report{before, after}
	for index, report := range reports {
		if err := validate(report); err != nil {
			return GrowthComparison{}, fmt.Errorf("checkreport: %s report: %s", sideNames[index],
				strings.TrimPrefix(err.Error(), "checkreport: "))
		}
	}
	if before.Mode != after.Mode {
		return GrowthComparison{Reason: fmt.Sprintf("the two reports run in %q and %q, which are not one model",
			before.Mode, after.Mode)}, nil
	}
	if reason := review.refusal(); reason != "" {
		return GrowthComparison{Reason: reason}, nil
	}
	charged := [2]GrowthSide{review.Match.Before, review.Match.After}
	sides := [2]growthSide{}
	for index, report := range reports {
		side, reason, err := growthSideOf(report, charged[index], sideNames[index])
		if err != nil {
			return GrowthComparison{}, err
		}
		if reason != "" {
			return GrowthComparison{Reason: reason}, nil
		}
		sides[index] = side
	}
	if reason := bindInputs(sides, review.Match.Positions); reason != "" {
		return GrowthComparison{Reason: reason}, nil
	}
	return scoreGrowth(sides[0].bound.Growth, sides[1].bound.Growth, review.EqualLengths), nil
}

// growthSide is one side as the trial reads it: the bound its report states, and
// the formals its source declares.
type growthSide struct {
	bound analysis.Bound
	// names and types are the declaration's parameters in order, each with the
	// type its source writes, so a charged position denotes the parameter that is
	// actually declared there.
	names []string
	types []string
}

// growthSideOf states one side: the standing and the bound its report entry
// carries, and the formals its source declares. The standing decides whether a
// whole bound is readable at all, and the source decides what a charged position
// denotes.
func growthSideOf(report Report, side GrowthSide, at string) (growthSide, string, error) {
	key := declarationKey{side.File, side.Name}
	state, carried := index(report)[key]
	if !carried {
		return growthSide{}, fmt.Sprintf("the %s report carries no entry for %s", at, identityOf(side)), nil
	}
	switch state.Status {
	case "ambiguous":
		return growthSide{}, fmt.Sprintf("the %s report states %s more than once, so no unique bound is matched",
			at, identityOf(side)), nil
	case "skipped":
		return growthSide{}, fmt.Sprintf("the %s report excludes %s by directive, so no bound is evaluated",
			at, identityOf(side)), nil
	case "partial":
		return growthSide{}, fmt.Sprintf("the %s report checks %s statement by statement, so no whole bound is stated",
			at, identityOf(side)), nil
	}
	slot, found := findingFor(report.Findings, key)
	if !found {
		return growthSide{}, fmt.Sprintf("the %s report states no bound for %s", at, identityOf(side)), nil
	}
	// The shared decoder owns the bound's meaning, so the finding is read back
	// through it rather than through its wire fields. validate decoded this very
	// finding already, so the error cannot follow a report accepted above; it is
	// returned rather than dropped.
	bound, err := boundOf(fmt.Sprintf("findings[%d].time", slot), report.Findings[slot].Time)
	if err != nil {
		return growthSide{}, "", err
	}
	switch {
	case bound.Growth == analysis.GrowthNone:
		return growthSide{}, fmt.Sprintf("the %s bound for %s asserts no growth class",
			at, identityOf(side)), nil
	case bound.Certainty != analysis.CertaintyEstablished:
		// [boundOf] admits a conditional bound only with the assumptions it lists,
		// so an outstanding assumption is exactly what keeps this from being an
		// established tight bound.
		return growthSide{}, fmt.Sprintf("the %s bound for %s rests on assumptions",
			at, identityOf(side)), nil
	}
	// A clamped size over one parameter, such as N = max(1, n), measures the same
	// thing as a signed magnitude only over a nonnegative domain. Over an integer
	// that may go negative the clamped count stays flat while the magnitude grows,
	// so the two are not the same size and this trial does not read one. The check
	// is the analyzer's own recognition of that size, never a reading of its prose.
	for _, dimension := range dimensionsOf(bound) {
		if dimension.SignedHalvingSize() {
			return growthSide{}, fmt.Sprintf("the %s bound for %s states the signed magnitude %q, which this "+
				"trial does not read", at, identityOf(side), dimension.Definition), nil
		}
	}
	if reason := settledReport(report, at); reason != "" {
		return growthSide{}, reason, nil
	}
	if side.Source == nil || side.Decl == nil {
		return growthSide{}, fmt.Sprintf("the %s side states no source declaration for %s", at, identityOf(side)), nil
	}
	// Provenance is settled before a single formal is read: [formalsOf] reads
	// the declaration's signature, and [supported] refuses a declaration that
	// is not the one its own file holds, before that signature exists to read.
	if reason := supported(side, at); reason != "" {
		return growthSide{}, reason, nil
	}
	names, types := formalsOf(side.Decl)
	if shadowed(side.Source, slices.Contains(types, "string")) {
		return growthSide{}, fmt.Sprintf("the %s side's file redeclares a predeclared type name, so its parameter types denote "+
			"nothing this trial reads", at), nil
	}
	return growthSide{bound: bound, names: names, types: types}, "", nil
}

// settledReport states why a report leaves the parameter spellings of one file
// open, and is empty when it does not. What is read below is a source's own
// spellings, and a local spelling settles a type only where nothing else the check
// saw puts another declaration of that name under it: a second selected file, an
// import inside the one file, and a file the analysis could not type each leave a
// spelling denoting something this one report's source cannot show.
func settledReport(report Report, at string) string {
	if len(report.Files) != 1 {
		return fmt.Sprintf("the %s report reads %d file(s), so the source it pairs does not settle the types "+
			"its siblings write", at, len(report.Files))
	}
	file := report.Files[0]
	switch {
	case !file.Selected:
		return fmt.Sprintf("the %s report does not select %s, so its parameter types are not settled here",
			at, file.Path)
	case file.Imports > 0:
		return fmt.Sprintf("the %s report states %d import(s) in %s, so its parameter types are not settled here",
			at, file.Imports, file.Path)
	case file.TypeGap:
		return fmt.Sprintf("the %s report states a type gap in %s, so its parameter types are not settled here",
			at, file.Path)
	}
	return ""
}

// findingFor returns the position of the finding carrying one identity. The index
// has already refused a repeated identity, so the first match is the entry.
func findingFor(findings []Finding, key declarationKey) (int, bool) {
	for slot := range findings {
		if (declarationKey{findings[slot].File, findings[slot].Name}) == key {
			return slot, true
		}
	}
	return 0, false
}

// growthTypes are the parameter types this trial reads, each by the one spelling
// its source writes: the two slice types whose lengths are read as slice lengths,
// the one integer type whose size is read as a count, and the one plain
// predeclared string type. [bindInputs] reads a string only as the single
// parameter at position 0 and its size only as the validated byte length, the
// exact form the analyzer's string rules state, so a string carries no assumption
// this trial does not state. A named type, a pointer, a map, an array or a
// qualified type is refused rather than guessed at.
//
// A byte is refused beside them: its size is bounded by its own type, so no
// unbounded count grows with it, and reading one as unbounded would be an
// assumption rather than a fact. The supported integer domain is therefore a
// nonnegative n that grows without bound, with its arithmetic fitting the machine
// word the reviewer's FittingArithmetic premise states; a slice length is
// nonnegative by construction.
var growthTypes = map[string]bool{"[]int": true, "[]byte": true, "int": true, "string": true}

// supported states why the trial does not read one side's source, and is empty
// when it does. The caller has settled that the side carries a source and a
// declaration, and this is the pairing's provenance, settled before any formal is
// read: the entry names the declaration, the file holds it once, and the form the
// trial reads is narrow on purpose, a free function with no type parameters in a
// file with no imports. The shadow check follows in the caller, because it reads
// the formals this gate keeps ahead of it. A parameter's own name scopes to the
// body, so it cannot shadow a signature spelling: a parameter named string does
// not shadow the predeclared type its own signature writes.
func supported(side GrowthSide, at string) string {
	if want := "func " + side.Decl.Name.Name; side.Name != want {
		return fmt.Sprintf("the %s entry names %q, which the source declares as %q", at, side.Name, want)
	}
	if reason := declaredOnce(side, at); reason != "" {
		return reason
	}
	switch {
	case side.Decl.Recv != nil:
		return fmt.Sprintf("the %s side scores the method %s, which this trial does not read", at, side.Name)
	case side.Decl.Type.TypeParams != nil:
		return fmt.Sprintf("the %s side scores the generic declaration %s, which this trial does not read",
			at, side.Name)
	case len(side.Source.Imports) > 0:
		return fmt.Sprintf("the %s side's file imports other sources, so its parameter types are not settled here",
			at)
	}
	return ""
}

// declaredOnce states why the file does not hold the declaration it is paired
// with, and is empty when it does. The pairing is only evidence if the file itself
// holds that one free function: a declaration parsed from another file names
// nothing here, and a name a file holds twice names two declarations, neither of
// which the pairing picks.
func declaredOnce(side GrowthSide, at string) string {
	matched := 0
	var found *ast.FuncDecl
	for _, decl := range side.Source.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Name.Name != side.Decl.Name.Name {
			continue
		}
		matched++
		found = fn
	}
	switch {
	case matched == 0:
		return fmt.Sprintf("the %s file declares no function named %s, so its parameters denote nothing here",
			at, side.Decl.Name.Name)
	case matched > 1:
		return fmt.Sprintf("the %s file states the name %s more than once, so no one declaration is paired",
			at, side.Decl.Name.Name)
	case found != side.Decl:
		return fmt.Sprintf("the %s declaration was not parsed from the file it is paired with", at)
	}
	return ""
}

// growthPredeclared are the predeclared type names a file may not redeclare while
// this trial reads its spellings: the supported parameter types themselves, and the
// element type a []byte spelling names. A file declaring one of them at the top
// level shadows the predeclared type, and the spelling then denotes something else
// entirely. "string" joins the set only where a comparison spells it: a string
// declaration beside a comparison that reads no string settles nothing this trial
// reads, so an unrelated one withdraws no slice or integer comparison.
var growthPredeclared = map[string]bool{"int": true, "byte": true}

// shadowed reports whether a file declares one of those names at the top level,
// counting "string" as one of them only when a charged comparison spells it.
func shadowed(file *ast.File, withString bool) bool {
	for _, decl := range file.Decls {
		switch node := decl.(type) {
		case *ast.FuncDecl:
			if shadowsPredeclared(node.Name.Name, withString) {
				return true
			}
		case *ast.GenDecl:
			for _, spec := range node.Specs {
				switch named := spec.(type) {
				case *ast.TypeSpec:
					if shadowsPredeclared(named.Name.Name, withString) {
						return true
					}
				case *ast.ValueSpec:
					for _, name := range named.Names {
						if shadowsPredeclared(name.Name, withString) {
							return true
						}
					}
				}
			}
		}
	}
	return false
}

// shadowsPredeclared reports whether one top-level name shadows a predeclared type
// name this trial reads over the given spellings.
func shadowsPredeclared(name string, withString bool) bool {
	if growthPredeclared[name] {
		return true
	}
	return withString && name == "string"
}

// formalsOf lists a declaration's parameters in order, each with its name and the
// type its source writes. A parameter the source leaves unnamed is listed as the
// blank, which no size can name.
func formalsOf(decl *ast.FuncDecl) (names, types []string) {
	for _, field := range decl.Type.Params.List {
		spelling := typeSpelling(field.Type)
		if len(field.Names) == 0 {
			names, types = append(names, "_"), append(types, spelling)
			continue
		}
		for _, name := range field.Names {
			names, types = append(names, name.Name), append(types, spelling)
		}
	}
	return names, types
}

// typeSpelling writes one parameter type back the way its source spells it. A
// shape it does not render reads as empty, and growthTypes holds no entry for the
// empty spelling.
func typeSpelling(expr ast.Expr) string {
	switch node := expr.(type) {
	case *ast.Ident:
		return node.Name
	case *ast.ArrayType:
		if node.Len == nil {
			return "[]" + typeSpelling(node.Elt)
		}
	}
	return ""
}

// bindInputs checks that the positions the match charges denote one input on each
// side: a parameter each source declares at every position it states, of one type
// on both sides, and the size each bound states for it naming the parameter
// actually declared at that position and stating the one unit that parameter's
// type carries: a validated byte length over a string, the exact slice length
// over a slice, a nonnegative or clamped integer unit over an integer, and no
// byte length over a nonstring.
//
// Every parameter the two sources declare is read, not only the charged ones. A
// position the match does not charge is still the same input on both sides, so a
// declaration that gained a parameter, that reordered one it does not charge, or
// that carries a parameter this trial does not read at one it does not charge, is
// not the same signature measured twice; scoring one against the other would
// compare two charges of unrelated work.
func bindInputs(sides [2]growthSide, positions []int) string {
	for _, position := range positions {
		for index, side := range sides {
			if position >= len(side.names) {
				return fmt.Sprintf("the %s declaration states %d parameter(s), so position %d names none",
					sideNames[index], len(side.names), position)
			}
		}
	}
	for index, side := range sides {
		for position, spelling := range side.types {
			if !growthTypes[spelling] {
				return fmt.Sprintf("the %s declaration states a parameter type at position %d this trial does "+
					"not read", sideNames[index], position)
			}
			if spelling == "string" && (position != 0 || len(side.types) != 1) {
				return fmt.Sprintf("the %s declaration states the string among %d parameter(s), and this trial "+
					"reads one plain string as the single parameter at position 0", sideNames[index],
					len(side.types))
			}
		}
	}
	if len(sides[0].names) != len(sides[1].names) {
		return fmt.Sprintf("the %s and %s declarations state %d and %d parameter(s), so they are not one signature",
			sideNames[0], sideNames[1], len(sides[0].names), len(sides[1].names))
	}
	for position := range sides[0].names {
		if sides[0].types[position] != sides[1].types[position] {
			return fmt.Sprintf("parameter %d differs: %s versus %s", position,
				sides[0].types[position], sides[1].types[position])
		}
	}
	for index, side := range sides {
		dimensions := dimensionsOf(side.bound)
		if len(dimensions) == 0 {
			// A constant bound measures no size, so this side binds none. Its
			// declaration still states the input it does not grow with, and that
			// input was checked above like every other.
			continue
		}
		if len(dimensions) > len(positions) {
			return fmt.Sprintf("the %s bound states %d size(s) the match charges no input for",
				sideNames[index], len(dimensions))
		}
		for rank, dimension := range dimensions {
			// The match lists its positions in the order each bound states its
			// sizes, so a dimension bound to a later position has the roles
			// exchanged, and a size stated for a parameter moved elsewhere names a
			// position that no longer holds it.
			declared := side.names[positions[rank]]
			if dimension.Name != declared {
				return fmt.Sprintf("the %s bound states the size %q where position %d is the parameter %q",
					sideNames[index], dimension.Name, positions[rank], declared)
			}
			// The unit follows the parameter type, checked through the shared
			// predicates the QA rules use: a string states its validated byte
			// length and nothing else, a slice states its exact slice length, an
			// integer states a nonnegative or clamped integer unit, and a byte
			// length states nothing over a nonstring. A name alone proves none of
			// these, so a validly encoded unit of one parameter type beside another
			// is refused here rather than scored over a unit the evidence does not
			// carry.
			spelling := side.types[positions[rank]]
			switch {
			case spelling == "string":
				if !complexityqa.ByteLengthConsistent(dimension) {
					return fmt.Sprintf("the %s bound pairs the string parameter %q with the size %q, which is "+
						"not its validated byte length", sideNames[index], declared, dimension.Definition)
				}
			case complexityqa.ByteLengthConsistent(dimension):
				return fmt.Sprintf("the %s bound states the byte length %q over the nonstring parameter %q, "+
					"which this trial does not read", sideNames[index], dimension.Definition, declared)
			case spelling == "int":
				if !complexityqa.IntegerUnitConsistent(dimension) {
					return fmt.Sprintf("the %s bound pairs the integer parameter %q with the size %q, which is "+
						"not a nonnegative or clamped integer unit", sideNames[index], declared, dimension.Definition)
				}
			case !complexityqa.SliceLengthConsistent(dimension):
				return fmt.Sprintf("the %s bound pairs the slice parameter %q with the size %q, which is "+
					"not its slice length", sideNames[index], declared, dimension.Definition)
			}
		}
	}
	return ""
}

// dimensionsOf lists the sizes a bound states in the order it states them.
func dimensionsOf(bound analysis.Bound) []analysis.Dimension {
	var dimensions []analysis.Dimension
	if bound.Dimension != (analysis.Dimension{}) {
		dimensions = append(dimensions, bound.Dimension)
	}
	if bound.InnerDimension != (analysis.Dimension{}) {
		dimensions = append(dimensions, bound.InnerDimension)
	}
	return dimensions
}

// scoreGrowth states the one direction the two classes carry over the stated
// domain. Both sides ranked means the domain orders them; the same class on both
// sides needs no order to be equal, and the positions those classes state were
// already bound to one input each; anything else is stated as unordered rather
// than ranked.
func scoreGrowth(before, after analysis.Growth, matched bool) GrowthComparison {
	beforeRank, beforeOrdered := rankOf(before, matched)
	afterRank, afterOrdered := rankOf(after, matched)
	switch {
	case beforeOrdered && afterOrdered:
		switch {
		case afterRank > beforeRank:
			return GrowthComparison{Direction: GrowthIncreased}
		case afterRank < beforeRank:
			return GrowthComparison{Direction: GrowthReduced}
		default:
			return GrowthComparison{Direction: GrowthEquivalent}
		}
	case before == after:
		return GrowthComparison{Direction: GrowthEquivalent}
	default:
		return GrowthComparison{Reason: fmt.Sprintf("the %s and %s bounds are not ordered over the stated domain",
			growthName(before), growthName(after))}
	}
}

// rankOf reads one growth class's rank in the order the stated domain allows.
func rankOf(growth analysis.Growth, matched bool) (int, bool) {
	if twoSized[growth] && !matched {
		return 0, false
	}
	rank, ordered := growthOrder[growth]
	return rank, ordered
}

// refusal states why the reviewer's premise does not yet license a direction. It
// reads the premise and the match only, never a report.
func (r GrowthReview) refusal() string {
	switch {
	case !r.SameTask:
		return "the reviewer has not established that the two declarations do the same task"
	case !r.Completes:
		return "the reviewer has not established that both declarations complete on the inputs compared"
	case !r.SameModel:
		return "the reviewer has not established that both sides were measured under one cost model"
	case !r.FittingArithmetic:
		return "the reviewer has not established that every operation succeeds and its arithmetic fits"
	case !r.DomainStated:
		return "the reviewer has not stated the input domain tied to these two sources"
	}
	match := r.Match
	if match.Before.File == "" || match.Before.Name == "" ||
		match.After.File == "" || match.After.Name == "" {
		return "the match does not name one declaration on each side"
	}
	if len(match.Positions) == 0 {
		return "the match charges no input position"
	}
	charged := make(map[int]bool, len(match.Positions))
	for _, position := range match.Positions {
		switch {
		case position < 0:
			return fmt.Sprintf("the match charges the negative parameter position %d", position)
		case charged[position]:
			return fmt.Sprintf("two charged inputs claim the parameter position %d", position)
		}
		charged[position] = true
	}
	return ""
}

// identityOf names one declaration in a reason, using the identity the shared index
// matches on and nothing a reader would take for a verdict.
func identityOf(side GrowthSide) string { return side.File + ": " + side.Name }
