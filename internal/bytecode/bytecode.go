// Package bytecode compiles a subset of Python to QuickPy stack instructions.
package bytecode

// Program starts at function zero (the module).
type Program struct {
	Functions []Function
}

type Function struct {
	Name   string
	Params []string
	Async  bool
	Code   []Instruction
}

type Instruction struct {
	Op    Op
	Arg   int
	Text  string
	Names []string // Trailing keyword names for Call.
	Line  int      // One-based source line.
}

type Op uint8

const (
	None Op = iota
	True
	False
	Int
	Float
	String
	Load
	Store
	Pop
	Dup
	List
	Tuple
	Dict
	GetItem
	SetItem // Consumes value, object, key (key on top).
	Attr
	Unary
	Binary
	Compare
	Jump // All branch targets are absolute instruction indices.
	JumpFalse
	JumpTrue
	Iter
	Next // Push next item or pop exhausted iterator and jump.
	FunctionRef
	Call
	Await
	Return
	Import
	Unpack  // Push items in reverse order.
	InPlace // Same operands and operator text as Binary; may mutate the left operand.
)
