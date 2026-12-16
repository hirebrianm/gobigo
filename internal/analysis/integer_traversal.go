package analysis

import (
	"go/ast"
	"go/token"
	"go/types"
)

const (
	integerSymbol         = "N"
	occupiedIntegerSymbol = "M"
)

// integerTraversalFacts checks the whole function before either scope
// gets a bound. Only the accumulator changes inside the loop body.
func (a *analyzer) integerTraversalFacts(declaration *ast.FuncDecl) (ast.Stmt, Dimension, bool) {
	if declaration.Body == nil || !a.integerSignature(declaration) || a.declarationHasProblems(declaration) {
		return nil, Dimension{}, false
	}
	body := declaration.Body.List
	if len(body) != 3 {
		return nil, Dimension{}, false
	}
	parameter, ok := a.searchParameter(declaration.Type.Params.List[0])
	if !ok {
		return nil, Dimension{}, false
	}
	accumulator, ok := a.zeroedAccumulator(body[0], declaration, body[1])
	if !ok || !a.returnsAccumulator(body[2], accumulator) {
		return nil, Dimension{}, false
	}
	if !a.integerLoop(body[1], parameter, accumulator) {
		return nil, Dimension{}, false
	}
	if !constantPerExecution(a.classifyStatement(body[0])) ||
		!constantPerExecution(a.classifyStatement(body[2])) {
		return nil, Dimension{}, false
	}
	return body[1], integerDimension(parameter), true
}

func (a *analyzer) composeIntegerTraversal(declaration *ast.FuncDecl) (classification, bool) {
	_, dimension, ok := a.integerTraversalFacts(declaration)
	if !ok {
		return classification{}, false
	}
	return linear(integerDeclarationEvidence(dimension), dimension,
		integerDeclarationReason(dimension)), true
}

func (a *analyzer) integerLoopDimension(loop ast.Stmt) (Dimension, bool) {
	declaration, ok := a.directDeclaration(loop, loopBody(loop))
	if !ok {
		return Dimension{}, false
	}
	proved, dimension, ok := a.integerTraversalFacts(declaration)
	if !ok || proved != loop {
		return Dimension{}, false
	}
	return dimension, true
}

func (a *analyzer) integerSignature(declaration *ast.FuncDecl) bool {
	if declaration.Recv != nil || declaration.Type.TypeParams != nil {
		return false
	}
	params := declaration.Type.Params.List
	if len(params) != 1 || len(params[0].Names) != 1 || !a.isPlainInt(params[0].Type) {
		return false
	}
	return a.resultIsPlainInt(declaration)
}

// The increment and addition have separate shape checks. Both must
// have an unconditional constant cost in the current model.
func (a *analyzer) integerLoop(loop ast.Stmt, parameter, accumulator *types.Var) bool {
	if a.integerConditionLoop(loop, parameter, accumulator) {
		return true
	}
	index, ok := a.integerIndex(loop, parameter)
	if !ok {
		return false
	}
	body := loopBody(loop)
	if !a.carriesBody(body, accumulator) {
		assign, ok := a.addendInto(body, accumulator)
		if !ok || index == nil || a.objectOf(assign.Rhs[0]) != index {
			return false
		}
	}
	return constantPerExecution(a.classifyStatement(body.List[0]))
}

// The counter is also the result. The strict comparison stops the loop
// before incrementing MaxInt. No initializer or post can change its progress.
func (a *analyzer) integerConditionLoop(loop ast.Stmt, parameter, accumulator *types.Var) bool {
	node, ok := loop.(*ast.ForStmt)
	if !ok || node.Init != nil || node.Post != nil {
		return false
	}
	condition, ok := node.Cond.(*ast.BinaryExpr)
	if !ok || condition.Op != token.LSS || a.objectOf(condition.X) != accumulator ||
		a.objectOf(condition.Y) != parameter {
		return false
	}
	if !a.carriesBody(node.Body, accumulator) || !constantPerExecution(a.classifyExpr(condition)) {
		return false
	}
	return constantPerExecution(a.classifyStatement(node.Body.List[0]))
}

func (a *analyzer) integerIndex(loop ast.Stmt, parameter *types.Var) (*types.Var, bool) {
	switch node := loop.(type) {
	case *ast.RangeStmt:
		return a.integerRangeIndex(node, parameter)
	case *ast.ForStmt:
		return a.integerCountedIndex(node, parameter)
	default:
		return nil, false
	}
}

// An integer range can omit its key. In that case only c++ qualifies.
func (a *analyzer) integerRangeIndex(loop *ast.RangeStmt, parameter *types.Var) (*types.Var, bool) {
	if a.objectOf(loop.X) != parameter || !declaresFreshVariables(loop) {
		return nil, false
	}
	if loop.Key == nil {
		return nil, true
	}
	if ident, ok := loop.Key.(*ast.Ident); !ok || ident.Name == "_" {
		return nil, false
	}
	index := a.objectOf(loop.Key)
	return index, index != nil
}

func (a *analyzer) integerCountedIndex(loop *ast.ForStmt, parameter *types.Var) (*types.Var, bool) {
	index, bound, ok := a.strictLoopHeader(loop)
	if !ok || a.objectOf(bound) != parameter {
		return nil, false
	}
	return index, true
}

func loopBody(loop ast.Stmt) *ast.BlockStmt {
	switch node := loop.(type) {
	case *ast.RangeStmt:
		return node.Body
	case *ast.ForStmt:
		return node.Body
	default:
		return nil
	}
}

func integerDimension(parameter *types.Var) Dimension {
	name := parameter.Name()
	symbol := integerSymbol
	if name == integerSymbol {
		symbol = occupiedIntegerSymbol
	}
	return Dimension{
		Name:       name,
		Symbol:     symbol,
		Definition: symbol + " = max(0, " + name + ")",
	}
}

func integerLoopReason(dimension Dimension) string {
	return "one loop entry costs Θ(1 + " + dimension.Symbol + ") for setup and one constant-time step per index"
}

func integerDeclarationReason(dimension Dimension) string {
	return "each call takes Θ(1 + " + dimension.Symbol + ") for a single traversal plus constant work " +
		"to initialize and return the accumulator"
}

func integerLoopEvidence(dimension Dimension) []string {
	return []string{
		"the loop makes " + dimension.Symbol + " passes and skips the body for a nonpositive limit",
		"the last index is strictly below the limit, so advancing it cannot overflow",
		"each pass takes constant time and a wrapped sum cannot change the iteration count",
	}
}

func integerDeclarationEvidence(dimension Dimension) []string {
	return []string{
		"the parameter is unchanged and determines all " + dimension.Symbol + " constant-time steps",
		"the function initializes and returns the accumulator even when the loop makes no passes",
	}
}
