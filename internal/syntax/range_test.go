package syntax

import (
	"go/ast"
	"go/token"
	"testing"
)

func TestTokenPositionRejectsOutOfFilePositions(t *testing.T) {
	f := token.NewFileSet().AddFile("fixture.go", 10, 5)
	for _, p := range []token.Pos{token.NoPos, 9, 16} {
		if got := tokenPosition(f, p); got.Valid() {
			t.Errorf("position %d: got %+v, want invalid", p, got)
		}
	}
	for _, p := range []token.Pos{10, 15} {
		if got := tokenPosition(f, p); !got.Valid() || got.Offset != int(p)-f.Base() {
			t.Errorf("position %d: got %+v, want offset %d", p, got, int(p)-f.Base())
		}
	}
	// A recovered node with an endpoint beyond EOF must not acquire an
	// apparently valid range by clamping that endpoint to EOF.
	n := &ast.BadExpr{From: 12, To: 16}
	if got := nodeRange(f, n); got.Valid() {
		t.Errorf("out-of-file node range: got %+v, want invalid", got)
	}
}
