package analysis

import (
	"go/ast"
	"go/token"
	"go/types"
)

// positiveGuard reports whether condition is one of the four spellings admitting exactly
// the positive integers: p > 0, 0 < p, p >= 1 and 1 <= p. The threshold must be the bare
// literal 0 or 1 and the other operand must be the exact parameter object, so named
// constants, other objects and any other operator are all refused.
func (a *analyzer) positiveGuard(condition *ast.BinaryExpr, variable *types.Var) bool {
	switch condition.Op {
	case token.GTR:
		return a.objectOf(condition.X) == variable && isIntegerLiteral(condition.Y, "0")
	case token.LSS:
		return isIntegerLiteral(condition.X, "0") && a.objectOf(condition.Y) == variable
	case token.GEQ:
		return a.objectOf(condition.X) == variable && isIntegerLiteral(condition.Y, "1")
	case token.LEQ:
		return isIntegerLiteral(condition.X, "1") && a.objectOf(condition.Y) == variable
	default:
		return false
	}
}
