package analysis_test

import (
	"errors"
	"fmt"
	"go/ast"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"strconv"
	"strings"
	"testing"
)

// fixtureAllowedImports is the closed set of decoded standard-library paths the
// restricted fixture checker admits before it loads anything: the imports the
// current fixture set holds, and nothing else. A C import, a local path, or any
// other standard-library path is refused, so the checker reads no signatures past
// this set.
var fixtureAllowedImports = map[string]bool{
	"encoding/hex": true,
	"fmt":          true,
	"strconv":      true,
	"strings":      true,
	"sync":         true,
}

// fixtureDiagnostic is one compiler diagnostic with its physical position
// resolved against the fixture's file set, which is what the anchor comparison
// reads.
type fixtureDiagnostic struct {
	Pos token.Position
	Msg string
}

// fixtureDiagnostics parses and type-checks one fixture in memory and returns
// the compiler's type diagnostics.
//
// The check is deliberately restricted and fails closed. A fixture that does
// not parse is refused. Every import must be a quoted path in
// fixtureAllowedImports, a gate that runs before anything is loaded, so a
// disallowed import never reaches the checker. The checker itself runs against
// go/importer.Default, which supplies the real signatures of the standard
// library without executing anything, and a diagnostic about an unresolved
// import is refused rather than collected, so a parse or import failure is
// never counted as an expected type error.
func fixtureDiagnostics(src string) ([]fixtureDiagnostic, error) {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, fixturePath, src, parser.AllErrors)
	if err != nil {
		return nil, fmt.Errorf("the fixture did not parse: %v", err)
	}
	for _, spec := range file.Imports {
		path, err := strconv.Unquote(spec.Path.Value)
		if err != nil {
			return nil, fmt.Errorf("a fixture import is not a string literal")
		}
		if !fixtureAllowedImports[path] {
			return nil, fmt.Errorf("the fixture import %q is outside the allowed set", path)
		}
	}
	var diagnostics, importFailures []fixtureDiagnostic
	conf := types.Config{
		Importer: importer.Default(),
		Error: func(err error) {
			// The same unwrap the analyzer's own summarizer relies on: the
			// callback does not always hand the checker error directly.
			var checkerErr types.Error
			if !errors.As(err, &checkerErr) {
				// Fail closed on an error shape this helper does not know.
				importFailures = append(importFailures, fixtureDiagnostic{Msg: fmt.Sprintf("%T: %v", err, err)})
				return
			}
			// Resolved physically, ignoring //line directives, exactly as the
			// analyzer's own evidence resolves positions: the anchor the
			// expectation is written against is a physical one.
			resolved := fixtureDiagnostic{Pos: fset.PositionFor(checkerErr.Pos, false), Msg: checkerErr.Msg}
			if strings.HasPrefix(resolved.Msg, "could not import") {
				importFailures = append(importFailures, resolved)
				return
			}
			diagnostics = append(diagnostics, resolved)
		},
	}
	// The callback holds every diagnostic; the aggregate error Check returns is
	// discarded for the same reason the analyzer's own check discards it.
	_, _ = conf.Check("demo", fset, []*ast.File{file}, nil)
	if len(importFailures) > 0 {
		return nil, fmt.Errorf("an import did not resolve: %s", formatDiagnostics(importFailures))
	}
	return diagnostics, nil
}

// formatDiagnostics renders diagnostics compactly, each message capped so a
// failure message stays short.
func formatDiagnostics(diagnostics []fixtureDiagnostic) string {
	parts := make([]string, 0, len(diagnostics))
	for _, diagnostic := range diagnostics {
		msg := diagnostic.Msg
		if len(msg) > 120 {
			msg = msg[:120] + "..."
		}
		parts = append(parts, "line "+strconv.Itoa(diagnostic.Pos.Line)+
			" column "+strconv.Itoa(diagnostic.Pos.Column)+": "+msg)
	}
	return strings.Join(parts, "; ")
}

// checkFixtureClean requires the fixture to parse, resolve inside the allowed
// import set, and type-check without a single diagnostic. Fixtures the hex rule
// accepts are expected clean: a diagnostic, or any refusal, fails the test.
func checkFixtureClean(t *testing.T, src string) {
	t.Helper()
	diagnostics, err := fixtureDiagnostics(src)
	if err != nil {
		t.Fatalf("the restricted fixture check refused the fixture: %v", err)
	}
	if len(diagnostics) != 0 {
		t.Fatalf("the fixture did not type-check cleanly: %s", formatDiagnostics(diagnostics))
	}
}

// checkFixtureIllTyped requires the fixture to carry exactly one compiler type
// diagnostic: the one at the fixture's unique anchor, carrying the expected
// message exactly. A missing diagnostic, an extra one, a diagnostic away from
// the anchor, or a different message all fail the test, and so does any
// refusal.
func checkFixtureIllTyped(t *testing.T, src, anchor, message string) {
	t.Helper()
	diagnostics, err := fixtureDiagnostics(src)
	if err != nil {
		t.Fatalf("the restricted fixture check refused the fixture: %v", err)
	}
	if err := matchFixtureDiagnostic(t, diagnostics, src, anchor, message); err != nil {
		t.Error(err)
	}
}

// matchFixtureDiagnostic requires exactly one diagnostic, positioned at the
// fixture's unique anchor and carrying the expected message exactly. It is
// separate from the check itself so its refusal paths can be tested offline
// with fixtures whose diagnostics differ from the expectation.
func matchFixtureDiagnostic(t *testing.T, diagnostics []fixtureDiagnostic, src, anchor, message string) error {
	if got := strings.Count(src, anchor); got != 1 {
		return fmt.Errorf("the anchor %q occurs %d times in the fixture, want exactly one", anchor, got)
	}
	if len(diagnostics) != 1 {
		return fmt.Errorf("the fixture carries %d type diagnostics, want exactly 1: %s",
			len(diagnostics), formatDiagnostics(diagnostics))
	}
	line, column := positionOf(t, src, anchor)
	diagnostic := diagnostics[0]
	if diagnostic.Pos.Line != line || diagnostic.Pos.Column != column {
		return fmt.Errorf("the diagnostic is at line %d column %d, want the anchor at line %d column %d: %s",
			diagnostic.Pos.Line, diagnostic.Pos.Column, line, column, diagnostic.Msg)
	}
	if diagnostic.Msg != message {
		return fmt.Errorf("the diagnostic is %q, want %q", diagnostic.Msg, message)
	}
	return nil
}

// TestFixtureCheckRefusesUnsupportedImports proves the import gate refuses
// every import outside the allowed set before anything is loaded: a C import,
// a standard-library path the fixture set does not hold, and a local path. The
// refusal is an error, never a diagnostic, and the fixture is never checked.
func TestFixtureCheckRefusesUnsupportedImports(t *testing.T) {
	tests := []struct {
		name string
		src  string
	}{
		{"C import", "package demo\n\nimport _ \"C\"\n\nfunc F() int { return 0 }\n"},
		{"standard-library path outside the fixture set", "package demo\n\nimport \"os\"\n\nfunc F() int { return len(\"x\") }\n"},
		{"local import path", "package demo\n\nimport \"./local\"\n\nfunc F() int { return 0 }\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			diagnostics, err := fixtureDiagnostics(tt.src)
			if err == nil {
				t.Errorf("the import was not refused; the fixture produced %d diagnostics", len(diagnostics))
			}
		})
	}
}

// TestFixtureCheckRefusesMalformedInput proves a fixture that does not parse is
// refused rather than given diagnostics: a parse failure is never counted as an
// expected type error.
func TestFixtureCheckRefusesMalformedInput(t *testing.T) {
	const src = "package demo\n\nfunc F( {}\n"
	diagnostics, err := fixtureDiagnostics(src)
	if err == nil {
		t.Errorf("the malformed fixture was not refused; it produced %d diagnostics", len(diagnostics))
	}
}

// TestFixtureCheckRejectsMismatchedExpectations proves the one-diagnostic
// expectation is exact: a wrong expected message, a diagnostic away from the
// anchor, and a fixture carrying extra diagnostics are all refused, so an
// unrelated or additional compiler error can never pass for the expected one.
func TestFixtureCheckRejectsMismatchedExpectations(t *testing.T) {
	const src = "package demo\n\nimport \"fmt\"\n\nfunc Hex(h [32]byte) string { return fmt.Sprintf(\"%x\", missing) }\n"
	diagnostics, err := fixtureDiagnostics(src)
	if err != nil {
		t.Fatalf("the fixture was refused: %v", err)
	}
	if len(diagnostics) != 1 {
		t.Fatalf("got %d diagnostics, want exactly 1: %s", len(diagnostics), formatDiagnostics(diagnostics))
	}
	t.Run("wrong expected message", func(t *testing.T) {
		if err := matchFixtureDiagnostic(t, diagnostics, src, "missing", "undefined: something"); err == nil {
			t.Error("a mismatched expected message was accepted")
		}
	})
	t.Run("diagnostic away from the anchor", func(t *testing.T) {
		if err := matchFixtureDiagnostic(t, diagnostics, src, "fmt.Sprintf(", "undefined: missing"); err == nil {
			t.Error("a diagnostic away from the anchor was accepted")
		}
	})
	t.Run("extra diagnostics", func(t *testing.T) {
		const extra = "package demo\n\nfunc F() int { return nope1 + nope2 }\n"
		multiple, err := fixtureDiagnostics(extra)
		if err != nil {
			t.Fatalf("the fixture was refused: %v", err)
		}
		if err := matchFixtureDiagnostic(t, multiple, extra, "nope1", "undefined: nope1"); err == nil {
			t.Error("extra diagnostics were accepted")
		}
	})
}

// TestFixtureCheckShadowedStringAlias pins the two shadow spellings the hex
// rule's own shadow test rests on, against the real compiler: a string aliased
// to a byte slice cannot receive the result of fmt.Sprintf — exactly one type
// diagnostic, at the return expression — while a string aliased to the empty
// interface is valid Go and type-checks cleanly.
func TestFixtureCheckShadowedStringAlias(t *testing.T) {
	t.Run("string aliased to a byte slice", func(t *testing.T) {
		src := "package demo\n\nimport \"fmt\"\n\ntype string = []byte\n\nfunc Hex(h [32]byte) string { return fmt.Sprintf(\"%x\", h) }\n"
		checkFixtureIllTyped(t, src, "fmt.Sprintf(",
			`cannot use fmt.Sprintf("%x", h) (value of type string) as string value in return statement`)
	})
	t.Run("string aliased to the empty interface", func(t *testing.T) {
		src := "package demo\n\nimport \"fmt\"\n\ntype string = interface{}\n\nfunc Hex(s string) string { return fmt.Sprintf(\"%x\", s) }\n"
		checkFixtureClean(t, src)
	})
}

// TestFixtureCheckPositionsIgnoreLineDirectives pins the diagnostic position to
// the fixture's physical layout. A //line directive rewrites the line a position
// denotes, but the anchor comparison reads physical positions — the ones
// positionOf derives from the source bytes — so a directive must not carry the
// diagnostic away from its anchor.
func TestFixtureCheckPositionsIgnoreLineDirectives(t *testing.T) {
	const src = "package demo\n//line overrides.go:401:1\nvar x=missing\n"
	diagnostics, err := fixtureDiagnostics(src)
	if err != nil {
		t.Fatalf("the fixture was refused: %v", err)
	}
	if len(diagnostics) != 1 {
		t.Fatalf("got %d diagnostics, want exactly 1: %s", len(diagnostics), formatDiagnostics(diagnostics))
	}
	if pos := diagnostics[0].Pos; pos.Line != 3 || pos.Column != 7 {
		t.Errorf("the diagnostic is at line %d column %d, want the physical line 3 column 7 of the fixture",
			pos.Line, pos.Column)
	}
	checkFixtureIllTyped(t, src, "missing", "undefined: missing")
}
