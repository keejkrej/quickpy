// Package token defines the lexical tokens of the Python programming
// language and basic operations on tokens (printing, predicates).
//
// Position contract (matches CPython's ast module):
//   - Line is 1-based.
//   - Col is a 0-based UTF-8 byte offset within the line.
//   - Offset is a 0-based UTF-8 byte offset within the file.
//   - Span.End is exclusive.
package token

import "fmt"

// Kind is the set of lexical token kinds of the Python programming language.
type Kind uint8

const (
	// Special tokens
	Illegal Kind = iota
	EndMarker
	Newline // logical newline (NEWLINE in CPython terms; non-logical NL is never emitted)
	Indent
	Dedent

	// Literals and names
	Name
	Number
	String
	FStringStart
	FStringMiddle
	FStringEnd
	TStringStart
	TStringMiddle
	TStringEnd

	// Delimiters
	LParen   // (
	RParen   // )
	LBracket // [
	RBracket // ]
	LBrace   // {
	RBrace   // }
	Comma    // ,
	Colon    // :
	Semi     // ;
	Dot      // .
	Ellipsis // ...
	RArrow   // ->

	// Operators
	Eq            // =
	ColonEq       // :=
	Plus          // +
	Minus         // -
	Star          // *
	DoubleStar    // **
	Slash         // /
	DoubleSlash   // //
	Percent       // %
	At            // @
	Amper         // &
	VBar          // |
	Caret         // ^
	Tilde         // ~
	LShift        // <<
	RShift        // >>
	Lt            // <
	Gt            // >
	LtEq          // <=
	GtEq          // >=
	EqEq          // ==
	NotEq         // !=
	PlusEq        // +=
	MinusEq       // -=
	StarEq        // *=
	DoubleStarEq  // **=
	SlashEq       // /=
	DoubleSlashEq // //=
	PercentEq     // %=
	AtEq          // @=
	AmperEq       // &=
	VBarEq        // |=
	CaretEq       // ^=
	LShiftEq      // <<=
	RShiftEq      // >>=
	Exclamation   // ! (f-string conversion marker)

	keywordBeg
	KwFalse
	KwNone
	KwTrue
	KwAnd
	KwAs
	KwAssert
	KwAsync
	KwAwait
	KwBreak
	KwClass
	KwContinue
	KwDef
	KwDel
	KwElif
	KwElse
	KwExcept
	KwFinally
	KwFor
	KwFrom
	KwGlobal
	KwIf
	KwImport
	KwIn
	KwIs
	KwLambda
	KwNonlocal
	KwNot
	KwOr
	KwPass
	KwRaise
	KwReturn
	KwTry
	KwWhile
	KwWith
	KwYield
	keywordEnd
)

var kindNames = [...]string{
	Illegal:       "ILLEGAL",
	EndMarker:     "ENDMARKER",
	Newline:       "NEWLINE",
	Indent:        "INDENT",
	Dedent:        "DEDENT",
	Name:          "NAME",
	Number:        "NUMBER",
	String:        "STRING",
	FStringStart:  "FSTRING_START",
	FStringMiddle: "FSTRING_MIDDLE",
	FStringEnd:    "FSTRING_END",
	TStringStart:  "TSTRING_START",
	TStringMiddle: "TSTRING_MIDDLE",
	TStringEnd:    "TSTRING_END",
	LParen:        "(",
	RParen:        ")",
	LBracket:      "[",
	RBracket:      "]",
	LBrace:        "{",
	RBrace:        "}",
	Comma:         ",",
	Colon:         ":",
	Semi:          ";",
	Dot:           ".",
	Ellipsis:      "...",
	RArrow:        "->",
	Eq:            "=",
	ColonEq:       ":=",
	Plus:          "+",
	Minus:         "-",
	Star:          "*",
	DoubleStar:    "**",
	Slash:         "/",
	DoubleSlash:   "//",
	Percent:       "%",
	At:            "@",
	Amper:         "&",
	VBar:          "|",
	Caret:         "^",
	Tilde:         "~",
	LShift:        "<<",
	RShift:        ">>",
	Lt:            "<",
	Gt:            ">",
	LtEq:          "<=",
	GtEq:          ">=",
	EqEq:          "==",
	NotEq:         "!=",
	PlusEq:        "+=",
	MinusEq:       "-=",
	StarEq:        "*=",
	DoubleStarEq:  "**=",
	SlashEq:       "/=",
	DoubleSlashEq: "//=",
	PercentEq:     "%=",
	AtEq:          "@=",
	AmperEq:       "&=",
	VBarEq:        "|=",
	CaretEq:       "^=",
	LShiftEq:      "<<=",
	RShiftEq:      ">>=",
	Exclamation:   "!",
	KwFalse:       "False",
	KwNone:        "None",
	KwTrue:        "True",
	KwAnd:         "and",
	KwAs:          "as",
	KwAssert:      "assert",
	KwAsync:       "async",
	KwAwait:       "await",
	KwBreak:       "break",
	KwClass:       "class",
	KwContinue:    "continue",
	KwDef:         "def",
	KwDel:         "del",
	KwElif:        "elif",
	KwElse:        "else",
	KwExcept:      "except",
	KwFinally:     "finally",
	KwFor:         "for",
	KwFrom:        "from",
	KwGlobal:      "global",
	KwIf:          "if",
	KwImport:      "import",
	KwIn:          "in",
	KwIs:          "is",
	KwLambda:      "lambda",
	KwNonlocal:    "nonlocal",
	KwNot:         "not",
	KwOr:          "or",
	KwPass:        "pass",
	KwRaise:       "raise",
	KwReturn:      "return",
	KwTry:         "try",
	KwWhile:       "while",
	KwWith:        "with",
	KwYield:       "yield",
}

// String returns the canonical spelling of the token kind (for operators and
// keywords) or its name (for token classes such as NAME or NUMBER).
func (k Kind) String() string {
	if int(k) < len(kindNames) && kindNames[k] != "" {
		return kindNames[k]
	}
	return fmt.Sprintf("Kind(%d)", k)
}

// IsKeyword reports whether the kind is a (hard) Python keyword. Soft
// keywords (match, case, type, _) are lexed as Name and resolved by the
// parser.
func (k Kind) IsKeyword() bool { return k > keywordBeg && k < keywordEnd }

var keywords map[string]Kind

func init() {
	keywords = make(map[string]Kind, keywordEnd-keywordBeg-1)
	for k := keywordBeg + 1; k < keywordEnd; k++ {
		keywords[kindNames[k]] = k
	}
}

// LookupKeyword maps an identifier to its keyword kind, if any.
func LookupKeyword(name string) (Kind, bool) {
	k, ok := keywords[name]
	return k, ok
}

// Position describes a location in the source. See the package documentation
// for the exact semantics of each field.
type Position struct {
	Offset int // byte offset in the file, 0-based
	Line   int // line number, 1-based
	Col    int // byte offset within the line, 0-based
}

func (p Position) String() string { return fmt.Sprintf("%d:%d", p.Line, p.Col+1) }

// Span is a half-open source range [Start, End).
type Span struct {
	Start Position
	End   Position
}

// Token is a single lexical token.
type Token struct {
	Kind Kind
	Lit  string // raw source text; empty for synthesized tokens (Dedent, EOF Newline)
	Span Span
}

func (t Token) String() string {
	switch t.Kind {
	case Name, Number, String, FStringStart, FStringMiddle, FStringEnd,
		TStringStart, TStringMiddle, TStringEnd:
		return fmt.Sprintf("%s(%q)", kindNames[t.Kind], t.Lit)
	}
	return t.Kind.String()
}
