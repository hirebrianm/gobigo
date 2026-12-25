package analysis_test

import (
	"go/ast"
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/analysis"
)

// validatedSwitchPrelude is the named enum the parser example returns and the
// constants its guard and switch hand back.
const validatedSwitchPrelude = `type Kind uint8

const Invalid Kind = 0

const Ping Kind = 1`

// validatedScan is the complete validation scan the shared rows use: the fresh
// flag, the unbound range over the original parameter and the one store behind
// the source-fixed condition.
const validatedScan = `ok := true; for _, r := range s { if r < ' ' || r == 127 { ok = false } }`

// TestValidatedSwitchParsers covers the scan-then-guard-then-switch parser the
// rules prove linear: the positive core over a named enum and a plain integer,
// the switch-only baseline that stays an established constant, and the near
// misses that must stay unknown. A refused shape must not leak the scan proof:
// no loop in its declaration may carry the linear record.
func TestValidatedSwitchParsers(t *testing.T) {
	const guard = `if !ok { return Invalid }`
	const tail = `switch s { case "ping": return Ping; default: return Invalid }`
	for _, tc := range []struct{ name, extra, sig, body, want string }{
		{"named enum result", "", "func Parse(s string) Kind", validatedScan + "; " + guard + "; " + tail, linearBound},
		{"plain int result", "", "func Parse(s string) int", validatedScan + "; if !ok { return 0 }; switch s { case \"ping\": return 1; default: return 0 }", linearBound},
		{"several labels and clauses", "", "func Parse(s string) Kind", validatedScan + "; " + guard + "; switch s { case \"ping\", \"pings\": return Ping; case \"pong\": return Ping; default: return Invalid }", linearBound},
		{"signed literal returns", "", "func Parse(s string) int", validatedScan + "; if !ok { return -1 }; switch s { case \"ping\": return +1; default: return 0 }", linearBound},
		{"switch only stays constant", "", "func Parse(s string) Kind", tail, establishedBound},
		{"switch missing", "", "func Parse(s string) Kind", validatedScan + "; " + guard + "; return Invalid", boundUnknown},
		{"guard with else", "", "func Parse(s string) Kind", validatedScan + "; if !ok { return Invalid } else { return Ping }; " + tail, boundUnknown},
		{"guard with init", "", "func Parse(s string) Kind", validatedScan + "; if v := !ok; v { return Invalid }; " + tail, boundUnknown},
		{"guard tests the flag itself", "", "func Parse(s string) Kind", validatedScan + "; if ok { return Ping }; " + tail, boundUnknown},
		{"guard condition is combined", "var flagged bool", "func Parse(s string) Kind", validatedScan + "; if !ok && !flagged { return Invalid }; " + tail, boundUnknown},
		{"guard returns a call", "func fallback() Kind { return Ping }", "func Parse(s string) Kind", validatedScan + "; if !ok { return fallback() }; " + tail, boundUnknown},
		{"guard returns a variable", "var zero Kind", "func Parse(s string) Kind", validatedScan + "; if !ok { return zero }; " + tail, boundUnknown},
		{"switch on another string", "var other string", "func Parse(s string) Kind", validatedScan + "; " + guard + "; switch other { case \"ping\": return Ping; default: return Invalid }", boundUnknown},
		{"switch with init", "", "func Parse(s string) Kind", validatedScan + "; " + guard + "; switch v := s; v { case \"ping\": return Ping; default: return Invalid }", boundUnknown},
		{"fallback return outside the switch", "", "func Parse(s string) Kind", validatedScan + "; " + guard + "; switch s { case \"ping\": return Ping }; return Invalid", boundUnknown},
		{"default returns a call", "func fallback() Kind { return Ping }", "func Parse(s string) Kind", validatedScan + "; " + guard + "; switch s { case \"ping\": return Ping; default: return fallback() }", boundUnknown},
		{"label is not fixed", "var label = \"ping\"", "func Parse(s string) Kind", validatedScan + "; " + guard + "; switch s { case label: return Ping; default: return Invalid }", boundUnknown},
		{"case returns a call", "func fallback() Kind { return Ping }", "func Parse(s string) Kind", validatedScan + "; " + guard + "; switch s { case \"ping\": return fallback(); default: return Invalid }", boundUnknown},
		{"scan breaks early", "", "func Parse(s string) Kind", "ok := true; for _, r := range s { if r < ' ' { ok = false; break } }; " + guard + "; " + tail, boundUnknown},
		{"shadowed true initializer", "const true = false", "func Parse(s string) Kind", validatedScan + "; " + guard + "; " + tail, boundUnknown},
		{"shadowed false store", "var false bool", "func Parse(s string) Kind", validatedScan + "; " + guard + "; " + tail, boundUnknown},
		{"statement between scan and guard", "var total int", "func Parse(s string) Kind", validatedScan + "; total++; " + guard + "; " + tail, boundUnknown},
		{"named result", "", "func Parse(s string) (kind Kind)", validatedScan + "; " + guard + "; " + tail, boundUnknown},
		{"bool result", "", "func Parse(s string) bool", validatedScan + "; if !ok { return false }; switch s { case \"ping\": return true; default: return false }", boundUnknown},
		{"string result", "", "func Parse(s string) string", validatedScan + "; if !ok { return \"\" }; switch s { case \"ping\": return \"p\"; default: return \"\" }", boundUnknown},
		{"method", "", "func (k Kind) Parse(s string) Kind", validatedScan + "; " + guard + "; " + tail, boundUnknown},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := decl(validatedSwitchPrelude, tc.extra, tc.sig+" { "+tc.body+" }")
			report, _ := analyzeSource(t, src)
			if report.IllTyped {
				t.Fatalf("invalid fixture: %v", report.TypeErrors)
			}
			parsed := declarationOf(t, report, "Parse")
			if got := describeBound(parsed); got != tc.want {
				t.Fatalf("bound = %s, want %s\n  reason: %s", got, tc.want, parsed.Reason)
			}
			if carriesAForeignFact(parsed) {
				t.Errorf("unexpected extra fact on the declaration")
			}
			var loops, switches []analysis.Result
			for _, r := range report.Results {
				if r.Target.Func != parsed.Target {
					continue
				}
				switch r.Target.Node.(type) {
				case *ast.RangeStmt:
					loops = append(loops, r)
				case *ast.SwitchStmt:
					switches = append(switches, r)
				}
			}
			if tc.want == boundUnknown {
				// The refused shape keeps its loop unproved: the scan proof
				// may not leak into a statement of a declaration the rule
				// did not recognize.
				for _, loop := range loops {
					if got := describeBound(loop); got == linearBound {
						t.Errorf("the refused shape still records the scan proof on its loop: %s", loop.Reason)
					}
				}
				return
			}
			if len(parsed.Time.Assumptions) != 0 {
				t.Errorf("assumptions = %v, want none", parsed.Time.Assumptions)
			}
			if tc.want == establishedBound {
				return
			}
			// The linear core: the declaration and its one scan carry the same
			// byte dimension and the validation facts, and neither claims
			// storage.
			dim := analysis.Dimension{Name: "s", Symbol: "n", Definition: "n = len(s) in bytes"}
			if len(loops) != 1 {
				t.Fatalf("expected one loop, found %d", len(loops))
			}
			if got := describeBound(loops[0]); got != linearBound || loops[0].Time.Dimension != dim {
				t.Errorf("loop = %s %+v, want %s %+v", got, loops[0].Time.Dimension, linearBound, dim)
			}
			if parsed.Time.Dimension != dim {
				t.Errorf("declaration dimension = %+v, want %+v", parsed.Time.Dimension, dim)
			}
			if parsed.Space != nil {
				t.Errorf("declaration states storage this rule does not infer: %+v", *parsed.Space)
			}
			text := parsed.Reason + " " + strings.Join(parsed.Time.Evidence, " ")
			for _, part := range []string{"one and four bytes", "invalid UTF-8", "checks every rune", "fixed cases"} {
				if !strings.Contains(text, part) {
					t.Errorf("missing %q in %s", part, text)
				}
			}
			// Only the scan is proved: the switch keeps its own unknown bound.
			if len(switches) != 1 || describeBound(switches[0]) != boundUnknown {
				t.Errorf("switch statement results = %d, want one unknown", len(switches))
			}
		})
	}
}
