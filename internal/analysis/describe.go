package analysis

import (
	"fmt"
	"go/ast"
	"go/token"
)

// unsupportedStatement names a statement shape the rules do not classify. The
// shapes the rules already name themselves are not listed here.
func unsupportedStatement(stmt ast.Stmt) string {
	switch stmt.(type) {
	case *ast.BranchStmt:
		return "control transfer is not analyzed; the cost of a branch target depends on the control flow " +
			"this analysis does not build"
	case *ast.SendStmt:
		return "a channel send's cost depends on which receiver is ready, which is a runtime scheduling " +
			"question the cost model does not cover"
	default:
		return fmt.Sprintf("%s is not a statement shape the rules classify", describe(stmt))
	}
}

// maxDescribeDepth is how many nesting levels describe descends through a chain
// before naming the rest as a chain. An unbounded descent would make the reason as
// long as a deeply nested chain's source; three levels name whether the construct
// is a call, an index, or a field without transcribing the chain.
const maxDescribeDepth = 3

// describe renders a short, stable name for a syntax node, so a reason can point
// at the construct it is about without quoting source or a checker message. No
// literal's contents appear: a literal is named by its kind.
func describe(node ast.Node) string { return describeDepth(node, maxDescribeDepth) }

// describeDepth is describe with the remaining nesting budget.
func describeDepth(node ast.Node, depth int) string {
	switch typed := node.(type) {
	case nil:
		return "nothing"
	case *ast.Ident:
		if typed.Name == "_" {
			return "the blank identifier"
		}
		return typed.Name
	case *ast.BasicLit:
		return "a " + literalName(typed.Kind)
	case *ast.CallExpr:
		return describeNested("the call to ", typed.Fun, depth)
	case *ast.BinaryExpr:
		return "the binary operation " + typed.Op.String()
	case *ast.UnaryExpr:
		return "the unary operation " + typed.Op.String()
	case *ast.ParenExpr:
		return "the parenthesized expression"
	case *ast.IndexExpr:
		return describeNested("the indexing of ", typed.X, depth)
	case *ast.SelectorExpr:
		return describeDepth(typed.Sel, depth-1)
	case *ast.StarExpr:
		return "a pointer type"
	case *ast.ArrayType:
		return "a slice or array type"
	case *ast.StructType:
		return "a struct type"
	case *ast.MapType:
		return "a map type"
	case *ast.ChanType:
		return "a channel type"
	case *ast.InterfaceType:
		return "an interface type"
	case *ast.FuncType:
		return "a function type"
	case *ast.FuncLit:
		return "the function literal"
	case *ast.CompositeLit:
		return "the composite literal"
	case *ast.Ellipsis:
		return "the variadic expansion"
	case *ast.TypeAssertExpr:
		return "the type assertion"
	case *ast.SliceExpr:
		return "the slice expression"
	case *ast.KeyValueExpr:
		return "the keyed element"
	default:
		return fmt.Sprintf("a %T", node)
	}
}

// describeNested names a node reached through a chain, stopping at the budget and
// saying the chain continues rather than repeating the framing per level.
func describeNested(frame string, node ast.Expr, depth int) string {
	if depth <= 0 {
		return frame + "a nested chain the rules do not descend through"
	}
	return frame + describeDepth(node, depth-1)
}

// literalName names a literal by its token kind rather than by its contents. The
// kind is the evidence the rules used, and the name is a fixed length however
// long the value is.
func literalName(kind token.Token) string {
	switch kind {
	case token.INT:
		return "integer literal"
	case token.FLOAT:
		return "floating-point literal"
	case token.IMAG:
		return "imaginary literal"
	case token.CHAR:
		return "rune literal"
	case token.STRING:
		return "string literal"
	default:
		return "literal"
	}
}
