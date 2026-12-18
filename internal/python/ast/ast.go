// Package ast declares the types used to represent Python abstract syntax
// trees, mirroring CPython's ast module: node names, field names, and field
// semantics match CPython's ASDL (Python.asdl) so that trees can be compared
// one-to-one against ast.parse output.
//
// Every node carries a token.Span with the same position contract as CPython
// (Line 1-based, Col 0-based UTF-8 bytes, half-open). Helper nodes that have
// no position attributes in CPython (Arguments, Comprehension, WithItem,
// MatchCase, Module) still carry a best-effort span here.
package ast

import "github.com/keejkrej/quickpy/internal/python/token"

// Node is implemented by all AST nodes.
type Node interface {
	// Pos returns the position of the first byte of the node.
	Pos() token.Position
	// End returns the position immediately after the last byte of the node.
	End() token.Position
}

// Base carries the source span of a node. It is embedded in every node type.
type Base struct {
	Span token.Span
}

func (b *Base) Pos() token.Position { return b.Span.Start }
func (b *Base) End() token.Position { return b.Span.End }

// Expr is implemented by all expression nodes.
type Expr interface {
	Node
	exprNode()
}

// Stmt is implemented by all statement nodes.
type Stmt interface {
	Node
	stmtNode()
}

// Pattern is implemented by all match-statement pattern nodes (CPython's
// pattern).
type Pattern interface {
	Node
	patternNode()
}

// TypeParam is implemented by all PEP 695 type parameter nodes (CPython's
// type_param).
type TypeParam interface {
	Node
	typeParamNode()
}

// ExprContext records how an expression is used, following CPython's
// expr_context. Expression parsing always produces Load; Store and Del are
// produced for assignment/deletion targets (including comprehension targets).
type ExprContext uint8

const (
	Load ExprContext = iota + 1
	Store
	Del
)

var exprContextNames = [...]string{Load: "Load", Store: "Store", Del: "Del"}

func (c ExprContext) String() string {
	if int(c) < len(exprContextNames) && exprContextNames[c] != "" {
		return exprContextNames[c]
	}
	return "ExprContext(?)"
}

// Operator is a binary operator (CPython's operator).
type Operator uint8

const (
	Add Operator = iota + 1
	Sub
	Mult
	MatMult
	Div
	Mod
	Pow
	LShift
	RShift
	BitOr
	BitXor
	BitAnd
	FloorDiv
)

var operatorNames = [...]string{
	Add: "Add", Sub: "Sub", Mult: "Mult", MatMult: "MatMult", Div: "Div",
	Mod: "Mod", Pow: "Pow", LShift: "LShift", RShift: "RShift",
	BitOr: "BitOr", BitXor: "BitXor", BitAnd: "BitAnd", FloorDiv: "FloorDiv",
}

func (op Operator) String() string {
	if int(op) < len(operatorNames) && operatorNames[op] != "" {
		return operatorNames[op]
	}
	return "Operator(?)"
}

// UnaryOperator is a unary operator (CPython's unaryop).
type UnaryOperator uint8

const (
	Invert UnaryOperator = iota + 1
	Not
	UAdd
	USub
)

var unaryOperatorNames = [...]string{Invert: "Invert", Not: "Not", UAdd: "UAdd", USub: "USub"}

func (op UnaryOperator) String() string {
	if int(op) < len(unaryOperatorNames) && unaryOperatorNames[op] != "" {
		return unaryOperatorNames[op]
	}
	return "UnaryOperator(?)"
}

// BoolOperator is a boolean operator (CPython's boolop).
type BoolOperator uint8

const (
	And BoolOperator = iota + 1
	Or
)

var boolOperatorNames = [...]string{And: "And", Or: "Or"}

func (op BoolOperator) String() string {
	if int(op) < len(boolOperatorNames) && boolOperatorNames[op] != "" {
		return boolOperatorNames[op]
	}
	return "BoolOperator(?)"
}

// CmpOp is a comparison operator (CPython's cmpop).
type CmpOp uint8

const (
	Eq CmpOp = iota + 1
	NotEq
	Lt
	LtE
	Gt
	GtE
	Is
	IsNot
	In
	NotIn
)

var cmpOpNames = [...]string{
	Eq: "Eq", NotEq: "NotEq", Lt: "Lt", LtE: "LtE", Gt: "Gt", GtE: "GtE",
	Is: "Is", IsNot: "IsNot", In: "In", NotIn: "NotIn",
}

func (op CmpOp) String() string {
	if int(op) < len(cmpOpNames) && cmpOpNames[op] != "" {
		return cmpOpNames[op]
	}
	return "CmpOp(?)"
}

// EllipsisValue is the Constant.Value representation of the `...` literal
// (Python's Ellipsis singleton).
type EllipsisValue struct{}

// --- expression nodes ---

// BoolOp is `a and b` / `a or b`. Chains of the same operator are flattened
// into a single node: `a or b or c` has three Values.
type BoolOp struct {
	Base
	Op     BoolOperator
	Values []Expr
}

// NamedExpr is an assignment expression `target := value`. Target is always
// a *Name with Store context.
type NamedExpr struct {
	Base
	Target Expr
	Value  Expr
}

// BinOp is a binary operation `left op right`.
type BinOp struct {
	Base
	Left  Expr
	Op    Operator
	Right Expr
}

// UnaryOp is a unary operation `op operand` (including `not`).
type UnaryOp struct {
	Base
	Op      UnaryOperator
	Operand Expr
}

// Lambda is `lambda params: body`.
type Lambda struct {
	Base
	Args *Arguments
	Body Expr
}

// IfExp is a conditional expression `body if test else orelse`.
type IfExp struct {
	Base
	Test   Expr
	Body   Expr
	OrElse Expr
}

// Dict is a dictionary display. Keys and Values are parallel; a nil Key
// marks a `**value` double-star unpacking entry.
type Dict struct {
	Base
	Keys   []Expr
	Values []Expr
}

// Set is a set display `{a, b}`.
type Set struct {
	Base
	Elts []Expr
}

// ListComp is `[elt for ...]`.
type ListComp struct {
	Base
	Elt        Expr
	Generators []*Comprehension
}

// SetComp is `{elt for ...}`.
type SetComp struct {
	Base
	Elt        Expr
	Generators []*Comprehension
}

// DictComp is `{key: value for ...}`.
type DictComp struct {
	Base
	Key        Expr
	Value      Expr
	Generators []*Comprehension
}

// GeneratorExp is `(elt for ...)`.
type GeneratorExp struct {
	Base
	Elt        Expr
	Generators []*Comprehension
}

// Await is `await value`.
type Await struct {
	Base
	Value Expr
}

// Yield is `yield` or `yield value`; Value is nil for a bare yield.
type Yield struct {
	Base
	Value Expr
}

// YieldFrom is `yield from value`.
type YieldFrom struct {
	Base
	Value Expr
}

// Compare is a comparison chain: `a < b <= c` is one node with Left a and
// parallel Ops/Comparators lists.
type Compare struct {
	Base
	Left        Expr
	Ops         []CmpOp
	Comparators []Expr
}

// Call is `func(args, keywords)`. Starred arguments appear in Args in source
// order; keyword and `**` arguments appear in Keywords.
type Call struct {
	Base
	Func     Expr
	Args     []Expr
	Keywords []*Keyword
}

// FormattedValue is a single `{...}` replacement field inside a JoinedStr.
// Conversion is -1 or the byte value of 's', 'r', or 'a'.
type FormattedValue struct {
	Base
	Value      Expr
	Conversion int
	FormatSpec *JoinedStr
}

// JoinedStr is an f-string literal (or the format spec of a replacement
// field): a sequence of Constant and FormattedValue values.
type JoinedStr struct {
	Base
	Values []Expr
}

// Constant is a literal. Value is one of:
//
//	nil, bool, int64, *big.Int, float64, complex128, string, []byte,
//	EllipsisValue
//
// Strings that contain lone surrogates (from \uXXXX escapes) are encoded as
// WTF-8, i.e. the surrogate code point encoded like a regular rune.
// Raw preserves the literal's source text (for implicitly concatenated
// strings this spans all segments, including the whitespace between them).
// Kind is "u" for u-prefixed string literals and "" otherwise, matching
// CPython's Constant.kind.
type Constant struct {
	Base
	Value any
	Raw   string
	Kind  string
}

// Attribute is `value.attr`.
type Attribute struct {
	Base
	Value Expr
	Attr  string
	Ctx   ExprContext
}

// Subscript is `value[slice]`.
type Subscript struct {
	Base
	Value Expr
	Slice Expr
	Ctx   ExprContext
}

// Starred is `*value` (in calls, displays, and assignment targets).
type Starred struct {
	Base
	Value Expr
	Ctx   ExprContext
}

// Name is an identifier.
type Name struct {
	Base
	Id  string
	Ctx ExprContext
}

// List is a list display `[a, b]`.
type List struct {
	Base
	Elts []Expr
	Ctx  ExprContext
}

// Tuple is a tuple display, with or without parentheses.
type Tuple struct {
	Base
	Elts []Expr
	Ctx  ExprContext
}

// Slice is `lower:upper:step` inside a subscript. All fields are optional.
type Slice struct {
	Base
	Lower Expr
	Upper Expr
	Step  Expr
}

func (*BoolOp) exprNode()         {}
func (*NamedExpr) exprNode()      {}
func (*BinOp) exprNode()          {}
func (*UnaryOp) exprNode()        {}
func (*Lambda) exprNode()         {}
func (*IfExp) exprNode()          {}
func (*Dict) exprNode()           {}
func (*Set) exprNode()            {}
func (*ListComp) exprNode()       {}
func (*SetComp) exprNode()        {}
func (*DictComp) exprNode()       {}
func (*GeneratorExp) exprNode()   {}
func (*Await) exprNode()          {}
func (*Yield) exprNode()          {}
func (*YieldFrom) exprNode()      {}
func (*Compare) exprNode()        {}
func (*Call) exprNode()           {}
func (*FormattedValue) exprNode() {}
func (*JoinedStr) exprNode()      {}
func (*Constant) exprNode()       {}
func (*Attribute) exprNode()      {}
func (*Subscript) exprNode()      {}
func (*Starred) exprNode()        {}
func (*Name) exprNode()           {}
func (*List) exprNode()           {}
func (*Tuple) exprNode()          {}
func (*Slice) exprNode()          {}

// --- helper nodes (not expressions) ---

// Comprehension is one `for target in iter [if ...]*` clause of a
// comprehension (CPython's comprehension; it has no position attributes
// there, but carries a span here).
type Comprehension struct {
	Base
	Target  Expr
	Iter    Expr
	Ifs     []Expr
	IsAsync bool
}

// Arguments is a parameter list (CPython's arguments; no position attributes
// there). Defaults align with the tail of PosOnlyArgs+Args; KwDefaults is
// parallel to KwOnlyArgs with nil for parameters without a default.
type Arguments struct {
	Base
	PosOnlyArgs []*Arg
	Args        []*Arg
	VarArg      *Arg
	KwOnlyArgs  []*Arg
	KwDefaults  []Expr
	KwArg       *Arg
	Defaults    []Expr
}

// Arg is a single parameter. Annotation is always nil for lambda parameters
// (annotations arrive with function definitions in a later phase).
type Arg struct {
	Base
	Arg        string
	Annotation Expr
}

// Keyword is a keyword argument `arg=value`, or `**value` when Arg is "".
type Keyword struct {
	Base
	Arg   string
	Value Expr
}

// --- statement nodes ---

// Module is a whole source file (CPython's Module; it has no position
// attributes there, but carries the file span here).
type Module struct {
	Base
	Body []Stmt
}

// FunctionDef is `def name(args): body`, with optional decorators, return
// annotation, and PEP 695 type parameters.
type FunctionDef struct {
	Base
	Name          string
	Args          *Arguments
	Body          []Stmt
	DecoratorList []Expr
	Returns       Expr
	TypeParams    []TypeParam
}

// AsyncFunctionDef is `async def name(args): body`.
type AsyncFunctionDef struct {
	Base
	Name          string
	Args          *Arguments
	Body          []Stmt
	DecoratorList []Expr
	Returns       Expr
	TypeParams    []TypeParam
}

// ClassDef is `class name(bases, keywords): body`.
type ClassDef struct {
	Base
	Name          string
	Bases         []Expr
	Keywords      []*Keyword
	Body          []Stmt
	DecoratorList []Expr
	TypeParams    []TypeParam
}

// Return is `return` or `return value`; Value is nil for a bare return.
type Return struct {
	Base
	Value Expr
}

// Delete is `del targets`. Targets carry Del context.
type Delete struct {
	Base
	Targets []Expr
}

// Assign is `targets = value`, with one target per `=` in a chain
// (`a = b = c` has two targets). Targets carry Store context.
type Assign struct {
	Base
	Targets []Expr
	Value   Expr
}

// TypeAlias is `type name[type_params] = value` (PEP 695). Name is always a
// *Name with Store context.
type TypeAlias struct {
	Base
	Name       Expr
	TypeParams []TypeParam
	Value      Expr
}

// AugAssign is `target op= value`.
type AugAssign struct {
	Base
	Target Expr
	Op     Operator
	Value  Expr
}

// AnnAssign is `target: annotation [= value]`. Simple is true for an
// unparenthesized Name target (CPython stores 1/0).
type AnnAssign struct {
	Base
	Target     Expr
	Annotation Expr
	Value      Expr
	Simple     bool
}

// For is `for target in iter: body [else: orelse]`.
type For struct {
	Base
	Target Expr
	Iter   Expr
	Body   []Stmt
	OrElse []Stmt
}

// AsyncFor is `async for target in iter: body [else: orelse]`.
type AsyncFor struct {
	Base
	Target Expr
	Iter   Expr
	Body   []Stmt
	OrElse []Stmt
}

// While is `while test: body [else: orelse]`.
type While struct {
	Base
	Test   Expr
	Body   []Stmt
	OrElse []Stmt
}

// If is `if test: body [elif/else: orelse]`. An elif chain nests: the elif
// becomes a single If statement in OrElse.
type If struct {
	Base
	Test   Expr
	Body   []Stmt
	OrElse []Stmt
}

// With is `with items: body`.
type With struct {
	Base
	Items []*WithItem
	Body  []Stmt
}

// AsyncWith is `async with items: body`.
type AsyncWith struct {
	Base
	Items []*WithItem
	Body  []Stmt
}

// Match is a `match subject:` statement with its case blocks.
type Match struct {
	Base
	Subject Expr
	Cases   []*MatchCase
}

// Raise is `raise [exc [from cause]]`.
type Raise struct {
	Base
	Exc   Expr
	Cause Expr
}

// Try is `try: body except...: handlers [else: orelse] [finally: finalbody]`.
type Try struct {
	Base
	Body      []Stmt
	Handlers  []*ExceptHandler
	OrElse    []Stmt
	FinalBody []Stmt
}

// TryStar is a try statement with `except*` handlers (PEP 654).
type TryStar struct {
	Base
	Body      []Stmt
	Handlers  []*ExceptHandler
	OrElse    []Stmt
	FinalBody []Stmt
}

// Assert is `assert test [, msg]`.
type Assert struct {
	Base
	Test Expr
	Msg  Expr
}

// Import is `import names`.
type Import struct {
	Base
	Names []*Alias
}

// ImportFrom is `from [dots][module] import names`. Module is "" for purely
// relative imports; Level counts the leading dots.
type ImportFrom struct {
	Base
	Module string
	Names  []*Alias
	Level  int
}

// Global is `global names`.
type Global struct {
	Base
	Names []string
}

// Nonlocal is `nonlocal names`.
type Nonlocal struct {
	Base
	Names []string
}

// ExprStmt is an expression used as a statement (CPython's Expr).
type ExprStmt struct {
	Base
	Value Expr
}

// Pass is `pass`.
type Pass struct {
	Base
}

// Break is `break`.
type Break struct {
	Base
}

// Continue is `continue`.
type Continue struct {
	Base
}

func (*FunctionDef) stmtNode()      {}
func (*AsyncFunctionDef) stmtNode() {}
func (*ClassDef) stmtNode()         {}
func (*Return) stmtNode()           {}
func (*Delete) stmtNode()           {}
func (*Assign) stmtNode()           {}
func (*TypeAlias) stmtNode()        {}
func (*AugAssign) stmtNode()        {}
func (*AnnAssign) stmtNode()        {}
func (*For) stmtNode()              {}
func (*AsyncFor) stmtNode()         {}
func (*While) stmtNode()            {}
func (*If) stmtNode()               {}
func (*With) stmtNode()             {}
func (*AsyncWith) stmtNode()        {}
func (*Match) stmtNode()            {}
func (*Raise) stmtNode()            {}
func (*Try) stmtNode()              {}
func (*TryStar) stmtNode()          {}
func (*Assert) stmtNode()           {}
func (*Import) stmtNode()           {}
func (*ImportFrom) stmtNode()       {}
func (*Global) stmtNode()           {}
func (*Nonlocal) stmtNode()         {}
func (*ExprStmt) stmtNode()         {}
func (*Pass) stmtNode()             {}
func (*Break) stmtNode()            {}
func (*Continue) stmtNode()         {}

// --- statement helper nodes ---

// ExceptHandler is one `except [type [as name]]:` clause (CPython's
// ExceptHandler; it has position attributes).
type ExceptHandler struct {
	Base
	Type Expr
	Name string
	Body []Stmt
}

// WithItem is one `context_expr [as optional_vars]` item of a with statement
// (CPython's withitem; no position attributes there).
type WithItem struct {
	Base
	ContextExpr  Expr
	OptionalVars Expr
}

// MatchCase is one `case pattern [if guard]:` block (CPython's match_case;
// no position attributes there).
type MatchCase struct {
	Base
	Pattern Pattern
	Guard   Expr
	Body    []Stmt
}

// Alias is one `name [as asname]` of an import statement (CPython's alias).
// Name is a dotted path for plain imports, or "*" for `from m import *`.
type Alias struct {
	Base
	Name   string
	AsName string
}

// --- match patterns ---

// MatchValue matches by equality against a literal or dotted-name value.
type MatchValue struct {
	Base
	Value Expr
}

// MatchSingleton matches None, True, or False by identity. Value is nil,
// true, or false.
type MatchSingleton struct {
	Base
	Value any
}

// MatchSequence is a sequence pattern `[p, ...]`, `(p, ...)`, or `p, ...`.
type MatchSequence struct {
	Base
	Patterns []Pattern
}

// MatchMapping is a mapping pattern `{key: p, ..., **rest}`. Rest is "" when
// no `**rest` is present.
type MatchMapping struct {
	Base
	Keys     []Expr
	Patterns []Pattern
	Rest     string
}

// MatchClass is a class pattern `cls(p, ..., kwd=p, ...)`.
type MatchClass struct {
	Base
	Cls         Expr
	Patterns    []Pattern
	KwdAttrs    []string
	KwdPatterns []Pattern
}

// MatchStar is `*name` or `*_` in a sequence pattern; Name is "" for `*_`.
type MatchStar struct {
	Base
	Name string
}

// MatchAs is a capture or wildcard pattern: `pattern as name`, a bare
// capture `name` (Pattern nil), or the wildcard `_` (Pattern nil, Name "").
type MatchAs struct {
	Base
	Pattern Pattern
	Name    string
}

// MatchOr is an or-pattern `p1 | p2 | ...`.
type MatchOr struct {
	Base
	Patterns []Pattern
}

func (*MatchValue) patternNode()     {}
func (*MatchSingleton) patternNode() {}
func (*MatchSequence) patternNode()  {}
func (*MatchMapping) patternNode()   {}
func (*MatchClass) patternNode()     {}
func (*MatchStar) patternNode()      {}
func (*MatchAs) patternNode()        {}
func (*MatchOr) patternNode()        {}

// --- type parameters (PEP 695 / PEP 696) ---

// TypeVar is a `T[: bound][= default]` type parameter.
type TypeVar struct {
	Base
	Name         string
	Bound        Expr
	DefaultValue Expr
}

// ParamSpec is a `**P[= default]` type parameter.
type ParamSpec struct {
	Base
	Name         string
	DefaultValue Expr
}

// TypeVarTuple is a `*Ts[= default]` type parameter.
type TypeVarTuple struct {
	Base
	Name         string
	DefaultValue Expr
}

func (*TypeVar) typeParamNode()      {}
func (*ParamSpec) typeParamNode()    {}
func (*TypeVarTuple) typeParamNode() {}
