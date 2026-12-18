// Package lexer implements a tokenizer for Python source code.
//
// The lexer follows the CPython tokenizer's behavior: it produces logical
// NEWLINE tokens, INDENT/DEDENT tokens from an indentation stack, suppresses
// newlines inside brackets, and tokenizes f-strings (and t-strings) with the
// PEP 701 scheme (FSTRING_START / FSTRING_MIDDLE / FSTRING_END with regular
// tokens inside replacement fields, including quote reuse and nesting).
//
// Comments are not emitted as tokens; they are collected on a side channel
// (see Lexer.Comments).
package lexer

import (
	"fmt"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/keejkrej/quickpy/internal/python/token"
)

// Error is a lexical error at a specific source position.
type Error struct {
	Pos token.Position
	Msg string
}

func (e *Error) Error() string { return fmt.Sprintf("%s: %s", e.Pos, e.Msg) }

// Comment is a comment collected on the side channel. Text includes the
// leading '#' and excludes the trailing newline.
type Comment struct {
	Text string
	Span token.Span
}

const tabSize = 8

type phaseKind uint8

const (
	phaseExpr phaseKind = iota // inside {...}, before any top-level ':'
	phaseSpec                  // inside the format spec after a top-level ':'
)

// fPhase is one open replacement field of an f-string. depth counts open
// (, [, { brackets inside the field's expression. midEmitted records that the
// format spec's final (possibly empty) MIDDLE token was already emitted, so
// the next '}' closes the field.
type fPhase struct {
	kind       phaseKind
	depth      int
	midEmitted bool
}

// fctx is one open f-string (or t-string) literal. When phases is empty the
// lexer is in literal-text mode; the top phase otherwise selects expression
// or format-spec mode.
type fctx struct {
	quote    byte
	qlen     int // 1 or 3
	raw      bool
	template bool // t-string
	start    token.Position
	phases   []fPhase
}

type bracket struct {
	ch  byte
	pos token.Position
}

// Lexer tokenizes a single Python source file.
type Lexer struct {
	src    []byte
	offset int
	line   int // 1-based
	col    int // 0-based byte column

	indents    []int
	altIndents []int // tab-size-1 columns, for tab consistency checks

	pendingDedents int
	brackets       []bracket
	fstack         []*fctx
	comments       []Comment

	atLineStart   bool // pending indentation processing for the current line
	lineHasTokens bool // a token was emitted on the current logical line
	done          bool
}

// New creates a Lexer for src. It fails if the source declares an encoding
// other than UTF-8 (or ASCII) in a PEP 263 coding cookie. A UTF-8 BOM is
// skipped.
func New(src []byte) (*Lexer, error) {
	bomLen := 0
	if len(src) >= 3 && src[0] == 0xEF && src[1] == 0xBB && src[2] == 0xBF {
		bomLen = 3
	}
	if err := checkEncoding(src[bomLen:]); err != nil {
		return nil, err
	}
	if i := firstInvalidUTF8(src[bomLen:]); i >= 0 {
		line, col := 1, 0
		for j := bomLen; j < bomLen+i; {
			if src[j] == '\r' {
				j++
				if j < bomLen+i && src[j] == '\n' {
					j++
				}
				line, col = line+1, 0
			} else if src[j] == '\n' {
				j++
				line, col = line+1, 0
			} else {
				_, size := utf8.DecodeRune(src[j:])
				j += size
				col += size
			}
		}
		return nil, &Error{
			Pos: token.Position{Offset: bomLen + i, Line: line, Col: col},
			Msg: fmt.Sprintf("invalid UTF-8 byte 0x%02x", src[bomLen+i]),
		}
	}
	return &Lexer{
		src:         src,
		offset:      bomLen,
		line:        1,
		col:         0,
		indents:     []int{0},
		altIndents:  []int{0},
		atLineStart: true,
	}, nil
}

var codingRe = regexp.MustCompile(`^[ \t\f]*#.*?coding[:=][ \t]*([-_.a-zA-Z0-9]+)`)

func firstInvalidUTF8(src []byte) int {
	for i := 0; i < len(src); {
		_, size := utf8.DecodeRune(src[i:])
		if size == 1 && src[i] >= utf8.RuneSelf {
			return i
		}
		i += size
	}
	return -1
}

func checkEncoding(src []byte) error {
	rest := src
	for lineNo := 1; lineNo <= 2 && len(rest) > 0; lineNo++ {
		line := rest
		if i := indexNewline(rest); i >= 0 {
			line = rest[:i]
			rest = rest[i:]
			if rest[0] == '\r' && len(rest) > 1 && rest[1] == '\n' {
				rest = rest[2:]
			} else {
				rest = rest[1:]
			}
		} else {
			rest = nil
		}
		m := codingRe.FindSubmatch(line)
		if m == nil {
			if lineNo == 1 {
				trimmed := strings.TrimLeft(string(line), " \t\f")
				if trimmed != "" && trimmed[0] != '#' {
					return nil
				}
			}
			continue
		}
		enc := strings.ToLower(string(m[1]))
		switch enc {
		case "utf-8", "utf8", "ascii", "us-ascii":
			return nil
		default:
			return &Error{
				Pos: token.Position{Line: lineNo, Col: 0},
				Msg: fmt.Sprintf("unsupported source encoding %q (only UTF-8 is supported)", enc),
			}
		}
	}
	return nil
}

func indexNewline(b []byte) int {
	for i, c := range b {
		if c == '\n' || c == '\r' {
			return i
		}
	}
	return -1
}

// Comments returns the comments collected so far, in source order.
func (l *Lexer) Comments() []Comment { return l.comments }

// Tokenize scans src to completion and returns all tokens (ending with
// EndMarker), the collected comments, and the first error encountered.
func Tokenize(src []byte) ([]token.Token, []Comment, error) {
	l, err := New(src)
	if err != nil {
		return nil, nil, err
	}
	var toks []token.Token
	for {
		tok, err := l.Next()
		if err != nil {
			return toks, l.Comments(), err
		}
		toks = append(toks, tok)
		if tok.Kind == token.EndMarker {
			return toks, l.Comments(), nil
		}
	}
}

// --- low-level cursor helpers ---

func (l *Lexer) pos() token.Position {
	return token.Position{Offset: l.offset, Line: l.line, Col: l.col}
}

func (l *Lexer) eof() bool { return l.offset >= len(l.src) }

func (l *Lexer) ch() byte {
	if l.eof() {
		return 0
	}
	return l.src[l.offset]
}

func (l *Lexer) peek(i int) byte {
	if l.offset+i >= len(l.src) {
		return 0
	}
	return l.src[l.offset+i]
}

// advance moves past n bytes that are known not to contain newlines.
func (l *Lexer) advance(n int) {
	l.offset += n
	l.col += n
}

// newlineWidth returns the byte width of a newline at the cursor (\n, \r\n,
// or \r), or 0.
func (l *Lexer) newlineWidth() int {
	switch l.ch() {
	case '\n':
		return 1
	case '\r':
		if l.peek(1) == '\n' {
			return 2
		}
		return 1
	}
	return 0
}

func (l *Lexer) consumeNewline() {
	l.offset += l.newlineWidth()
	l.line++
	l.col = 0
}

func (l *Lexer) errorf(pos token.Position, format string, args ...any) error {
	return &Error{Pos: pos, Msg: fmt.Sprintf(format, args...)}
}

func (l *Lexer) makeToken(kind token.Kind, start token.Position) token.Token {
	return token.Token{
		Kind: kind,
		Lit:  string(l.src[start.Offset:l.offset]),
		Span: token.Span{Start: start, End: l.pos()},
	}
}

// topFExpr returns the innermost f-string context if the lexer is currently
// inside a replacement-field expression, and the active phase.
func (l *Lexer) topFExpr() (*fctx, *fPhase) {
	if len(l.fstack) == 0 {
		return nil, nil
	}
	f := l.fstack[len(l.fstack)-1]
	if len(f.phases) == 0 {
		return nil, nil
	}
	ph := &f.phases[len(f.phases)-1]
	if ph.kind != phaseExpr {
		return nil, nil
	}
	return f, ph
}

// --- main loop ---

// Next returns the next token. After the input is exhausted it returns
// EndMarker forever.
func (l *Lexer) Next() (token.Token, error) {
	for {
		if l.pendingDedents > 0 {
			l.pendingDedents--
			p := l.pos()
			return token.Token{Kind: token.Dedent, Span: token.Span{Start: p, End: p}}, nil
		}

		if l.done {
			p := l.pos()
			return token.Token{Kind: token.EndMarker, Span: token.Span{Start: p, End: p}}, nil
		}

		// f-string literal text or format-spec text mode.
		if len(l.fstack) > 0 {
			f := l.fstack[len(l.fstack)-1]
			inSpec := false
			if n := len(f.phases); n > 0 {
				if f.phases[n-1].kind == phaseSpec {
					inSpec = true
				} else {
					// Expression mode: fall through to regular scanning.
					goto scan
				}
			}
			return l.lexFStringText(f, inSpec)
		}

	scan:
		if l.atLineStart && len(l.brackets) == 0 && len(l.fstack) == 0 {
			tok, emitted, err := l.scanLineStart()
			if err != nil {
				return token.Token{}, err
			}
			if emitted {
				l.lineHasTokens = true
				return tok, nil
			}
			continue
		}

		// Skip intra-line whitespace.
		for {
			switch l.ch() {
			case ' ', '\t', '\f':
				l.advance(1)
				continue
			}
			break
		}

		if l.eof() {
			return l.lexEOF()
		}

		// Explicit line continuation.
		if l.ch() == '\\' {
			backslashPos := l.pos()
			l.advance(1)
			if w := l.newlineWidth(); w > 0 {
				l.consumeNewline()
				continue
			}
			if l.eof() {
				return token.Token{}, l.errorf(backslashPos, "unexpected EOF after line continuation character")
			}
			return token.Token{}, l.errorf(backslashPos, "unexpected character after line continuation character")
		}

		// Newlines: logical NEWLINE, or implicit continuation (skipped).
		if w := l.newlineWidth(); w > 0 {
			_, fexpr := l.topFExpr()
			if len(l.brackets) > 0 || fexpr != nil {
				l.consumeNewline()
				continue
			}
			if !l.lineHasTokens {
				l.consumeNewline()
				l.atLineStart = true
				continue
			}
			// CPython reports the NEWLINE end on the same line, one past
			// the newline character(s), not at column 0 of the next line.
			start := l.pos()
			end := token.Position{Offset: start.Offset + w, Line: start.Line, Col: start.Col + w}
			lit := string(l.src[start.Offset : start.Offset+w])
			l.consumeNewline()
			l.lineHasTokens = false
			l.atLineStart = true
			return token.Token{Kind: token.Newline, Lit: lit, Span: token.Span{Start: start, End: end}}, nil
		}

		if l.ch() == '#' {
			l.lexComment()
			continue
		}

		tok, err := l.lexToken()
		if err != nil {
			return token.Token{}, err
		}
		l.lineHasTokens = true
		return tok, nil
	}
}

func (l *Lexer) lexEOF() (token.Token, error) {
	if len(l.fstack) > 0 {
		f := l.fstack[len(l.fstack)-1]
		return token.Token{}, l.errorf(f.start, "unterminated f-string literal (detected at line %d)", l.line)
	}
	if len(l.brackets) > 0 {
		b := l.brackets[len(l.brackets)-1]
		return token.Token{}, l.errorf(b.pos, "'%c' was never closed", b.ch)
	}
	if l.lineHasTokens {
		l.lineHasTokens = false
		p := l.pos()
		return token.Token{Kind: token.Newline, Span: token.Span{Start: p, End: p}}, nil
	}
	if len(l.indents) > 1 {
		l.pendingDedents = len(l.indents) - 1
		l.indents = l.indents[:1]
		l.altIndents = l.altIndents[:1]
		l.pendingDedents--
		p := l.pos()
		return token.Token{Kind: token.Dedent, Span: token.Span{Start: p, End: p}}, nil
	}
	l.done = true
	p := l.pos()
	return token.Token{Kind: token.EndMarker, Span: token.Span{Start: p, End: p}}, nil
}

// scanLineStart handles indentation at the start of a logical line. Blank and
// comment-only lines are consumed entirely. It returns an Indent token when
// one is emitted; dedents are queued in pendingDedents.
func (l *Lexer) scanLineStart() (token.Token, bool, error) {
	for {
		lineStart := l.pos()
		col, altCol := 0, 0
		for {
			switch l.ch() {
			case ' ':
				col++
				altCol++
			case '\t':
				col = (col/tabSize + 1) * tabSize
				altCol++
			case '\f':
				col, altCol = 0, 0
			default:
				goto measured
			}
			l.advance(1)
		}
	measured:
		if l.eof() {
			// Whitespace-only final line: nothing to do here.
			l.atLineStart = false
			return token.Token{}, false, nil
		}
		if w := l.newlineWidth(); w > 0 {
			l.consumeNewline()
			continue // blank line
		}
		if l.ch() == '#' {
			l.lexComment()
			if l.eof() {
				l.atLineStart = false
				return token.Token{}, false, nil
			}
			l.consumeNewline()
			continue // comment-only line
		}

		// A real token follows: compare indentation.
		l.atLineStart = false
		top := l.indents[len(l.indents)-1]
		altTop := l.altIndents[len(l.altIndents)-1]
		switch {
		case col > top:
			if altCol <= altTop {
				return token.Token{}, false, l.errorf(lineStart, "inconsistent use of tabs and spaces in indentation")
			}
			l.indents = append(l.indents, col)
			l.altIndents = append(l.altIndents, altCol)
			return l.makeToken(token.Indent, lineStart), true, nil
		case col < top:
			for len(l.indents) > 1 && col < l.indents[len(l.indents)-1] {
				l.indents = l.indents[:len(l.indents)-1]
				l.altIndents = l.altIndents[:len(l.altIndents)-1]
				l.pendingDedents++
			}
			if col != l.indents[len(l.indents)-1] {
				return token.Token{}, false, l.errorf(lineStart, "unindent does not match any outer indentation level")
			}
			if altCol != l.altIndents[len(l.altIndents)-1] {
				return token.Token{}, false, l.errorf(lineStart, "inconsistent use of tabs and spaces in indentation")
			}
			return token.Token{}, false, nil
		default:
			if altCol != altTop {
				return token.Token{}, false, l.errorf(lineStart, "inconsistent use of tabs and spaces in indentation")
			}
			return token.Token{}, false, nil
		}
	}
}

func (l *Lexer) lexComment() {
	start := l.pos()
	for !l.eof() && l.newlineWidth() == 0 {
		_, size := l.decodeRune()
		l.advance(size)
	}
	l.comments = append(l.comments, Comment{
		Text: string(l.src[start.Offset:l.offset]),
		Span: token.Span{Start: start, End: l.pos()},
	})
}

func (l *Lexer) decodeRune() (rune, int) {
	r, size := utf8.DecodeRune(l.src[l.offset:])
	return r, size
}

// --- token dispatch ---

func (l *Lexer) lexToken() (token.Token, error) {
	c := l.ch()
	switch {
	case c == '\'' || c == '"':
		return l.lexStringLike(l.pos(), "")
	case isDigit(c) || (c == '.' && isDigit(l.peek(1))):
		return l.lexNumber()
	case isASCIIIdentStart(c) || c >= utf8.RuneSelf:
		return l.lexName()
	default:
		return l.lexOperator()
	}
}

// --- identifiers, keywords, string prefixes ---

func isDigit(c byte) bool { return '0' <= c && '9' >= c }

func isASCIIIdentStart(c byte) bool {
	return c == '_' || ('a' <= c && c <= 'z') || ('A' <= c && c <= 'Z')
}

func isASCIIIdentCont(c byte) bool {
	return isASCIIIdentStart(c) || isDigit(c)
}

// isIdentStart approximates Python's XID_Start (plus '_'). The difference
// from exact XID_Start (NFKC closure exclusions) does not matter for code
// that CPython itself accepts.
func isIdentStart(r rune) bool {
	if r < utf8.RuneSelf {
		return isASCIIIdentStart(byte(r))
	}
	return unicode.IsLetter(r) || unicode.In(r, unicode.Nl, unicode.Other_ID_Start)
}

func isIdentCont(r rune) bool {
	if r < utf8.RuneSelf {
		return isASCIIIdentCont(byte(r))
	}
	return isIdentStart(r) ||
		unicode.In(r, unicode.Mn, unicode.Mc, unicode.Nd, unicode.Pc, unicode.Other_ID_Continue)
}

// validStringPrefixes maps the lowercased prefix to (isFString, isTString).
var validStringPrefixes = map[string][2]bool{
	"r": {false, false}, "b": {false, false}, "u": {false, false},
	"br": {false, false}, "rb": {false, false},
	"f": {true, false}, "fr": {true, false}, "rf": {true, false},
	"t": {false, true}, "tr": {false, true}, "rt": {false, true},
}

func (l *Lexer) lexName() (token.Token, error) {
	start := l.pos()
	for !l.eof() {
		c := l.ch()
		if c < utf8.RuneSelf {
			if !isASCIIIdentCont(c) {
				break
			}
			l.advance(1)
			continue
		}
		r, size := l.decodeRune()
		if r == utf8.RuneError && size == 1 {
			return token.Token{}, l.errorf(l.pos(), "invalid UTF-8 byte 0x%02x", c)
		}
		if l.offset == start.Offset {
			if !isIdentStart(r) {
				return token.Token{}, l.errorf(l.pos(), "invalid character %q", r)
			}
		} else if !isIdentCont(r) {
			break
		}
		l.advance(size)
	}
	name := string(l.src[start.Offset:l.offset])

	// String literal with a prefix (r"", rb'', f"", ...)?
	if c := l.ch(); (c == '\'' || c == '"') && len(name) <= 2 {
		if _, ok := validStringPrefixes[strings.ToLower(name)]; ok {
			return l.lexStringLike(start, name)
		}
	}

	if kw, ok := token.LookupKeyword(name); ok {
		return l.makeToken(kw, start), nil
	}
	return l.makeToken(token.Name, start), nil
}

// --- numbers ---

func (l *Lexer) lexNumber() (token.Token, error) {
	start := l.pos()

	// scanDigits consumes digit ('_'? digit)* where pred defines a digit.
	scanDigits := func(pred func(byte) bool, kind string) (int, error) {
		n := 0
		for {
			for pred(l.ch()) {
				l.advance(1)
				n++
			}
			if l.ch() == '_' {
				if !pred(l.peek(1)) {
					return n, l.errorf(l.pos(), "invalid %s literal", kind)
				}
				l.advance(1)
				continue
			}
			return n, nil
		}
	}
	isHex := func(c byte) bool {
		return isDigit(c) || ('a' <= c && c <= 'f') || ('A' <= c && c <= 'F')
	}
	isOct := func(c byte) bool { return '0' <= c && c <= '7' }
	isBin := func(c byte) bool { return c == '0' || c == '1' }
	isDec := func(c byte) bool { return isDigit(c) }

	finish := func(kind string) (token.Token, error) {
		if c := l.ch(); c >= utf8.RuneSelf {
			if r, _ := l.decodeRune(); isIdentStart(r) {
				return token.Token{}, l.errorf(start, "invalid %s literal", kind)
			}
		} else if isASCIIIdentCont(c) {
			return token.Token{}, l.errorf(start, "invalid %s literal", kind)
		}
		return l.makeToken(token.Number, start), nil
	}

	if l.ch() == '0' {
		switch l.peek(1) {
		case 'x', 'X':
			l.advance(2)
			if l.ch() == '_' && isHex(l.peek(1)) {
				l.advance(1)
			}
			if n, err := scanDigits(isHex, "hexadecimal"); err != nil {
				return token.Token{}, err
			} else if n == 0 {
				return token.Token{}, l.errorf(start, "invalid hexadecimal literal")
			}
			return finish("hexadecimal")
		case 'o', 'O':
			l.advance(2)
			if l.ch() == '_' && isOct(l.peek(1)) {
				l.advance(1)
			}
			if n, err := scanDigits(isOct, "octal"); err != nil {
				return token.Token{}, err
			} else if n == 0 {
				return token.Token{}, l.errorf(start, "invalid octal literal")
			}
			return finish("octal")
		case 'b', 'B':
			l.advance(2)
			if l.ch() == '_' && isBin(l.peek(1)) {
				l.advance(1)
			}
			if n, err := scanDigits(isBin, "binary"); err != nil {
				return token.Token{}, err
			} else if n == 0 {
				return token.Token{}, l.errorf(start, "invalid binary literal")
			}
			return finish("binary")
		}
	}

	isFloat := false
	hasNonZero := false
	intDigits := 0
	if l.ch() != '.' {
		digitsStart := l.offset
		n, err := scanDigits(isDec, "decimal")
		if err != nil {
			return token.Token{}, err
		}
		intDigits = n
		for _, c := range l.src[digitsStart:l.offset] {
			if c >= '1' && c <= '9' {
				hasNonZero = true
			}
		}
	}
	if l.ch() == '.' {
		isFloat = true
		l.advance(1)
		if isDigit(l.ch()) {
			if _, err := scanDigits(isDec, "decimal"); err != nil {
				return token.Token{}, err
			}
		}
	}
	if c := l.ch(); c == 'e' || c == 'E' {
		next := l.peek(1)
		if isDigit(next) || ((next == '+' || next == '-') && isDigit(l.peek(2))) {
			isFloat = true
			l.advance(1)
			if l.ch() == '+' || l.ch() == '-' {
				l.advance(1)
			}
			if _, err := scanDigits(isDec, "decimal"); err != nil {
				return token.Token{}, err
			}
		}
	}
	isImaginary := false
	if c := l.ch(); c == 'j' || c == 'J' {
		isImaginary = true
		l.advance(1)
	}
	if !isFloat && !isImaginary && intDigits > 1 && l.src[start.Offset] == '0' && hasNonZero {
		return token.Token{}, l.errorf(start,
			"leading zeros in decimal integer literals are not permitted; use an 0o prefix for octal integers")
	}
	return finish("decimal")
}

// --- plain string literals ---

// lexStringLike lexes a string literal starting at start whose prefix (if
// any) has already been consumed. The cursor is on the opening quote.
func (l *Lexer) lexStringLike(start token.Position, prefix string) (token.Token, error) {
	lower := strings.ToLower(prefix)
	raw := strings.Contains(lower, "r")
	if fs, ok := validStringPrefixes[lower]; ok && (fs[0] || fs[1]) {
		return l.lexFStringStart(start, raw, fs[1])
	}

	quote := l.ch()
	qlen := 1
	l.advance(1)
	if l.ch() == quote && l.peek(1) == quote {
		qlen = 3
		l.advance(2)
	}

	for {
		if l.eof() {
			return token.Token{}, l.errorf(start, "unterminated string literal (detected at line %d)", l.line)
		}
		if w := l.newlineWidth(); w > 0 {
			if qlen == 1 {
				return token.Token{}, l.errorf(start, "unterminated string literal (detected at line %d)", l.line)
			}
			l.consumeNewline()
			continue
		}
		c := l.ch()
		if c == '\\' {
			l.advance(1)
			if w := l.newlineWidth(); w > 0 {
				l.consumeNewline()
			} else if !l.eof() {
				l.advance(1)
			}
			continue
		}
		if c == quote {
			if qlen == 1 {
				l.advance(1)
				return l.makeToken(token.String, start), nil
			}
			if l.peek(1) == quote && l.peek(2) == quote {
				l.advance(3)
				return l.makeToken(token.String, start), nil
			}
		}
		l.advance(1)
	}
}

// --- f-strings / t-strings ---

func (l *Lexer) lexFStringStart(start token.Position, raw, template bool) (token.Token, error) {
	quote := l.ch()
	qlen := 1
	l.advance(1)
	if l.ch() == quote && l.peek(1) == quote {
		qlen = 3
		l.advance(2)
	}
	l.fstack = append(l.fstack, &fctx{
		quote:    quote,
		qlen:     qlen,
		raw:      raw,
		template: template,
		start:    start,
	})
	kind := token.FStringStart
	if template {
		kind = token.TStringStart
	}
	return l.makeToken(kind, start), nil
}

// lexFStringText scans literal text (or format-spec text when inSpec is set)
// of the innermost f-string. It returns a MIDDLE token for accumulated text,
// or handles the terminator it stopped at (closing quote, '{', or '}').
//
// MIDDLE token boundaries follow the CPython tokenizer exactly:
//   - In literal text, '{{' and '}}' escapes split MIDDLE tokens: the first
//     brace is included in the preceding token and the second brace is
//     skipped (a one-column gap between tokens).
//   - In a format spec there are no brace escapes; every '{' opens a nested
//     replacement field. Before the '}' that closes the field, a MIDDLE is
//     always emitted, even when it is empty (zero-width).
//
// Every MIDDLE's Lit therefore equals the source slice of its span.
func (l *Lexer) lexFStringText(f *fctx, inSpec bool) (token.Token, error) {
	start := l.pos()
	middleKind := token.FStringMiddle
	endKind := token.FStringEnd
	if f.template {
		middleKind = token.TStringMiddle
		endKind = token.TStringEnd
	}
	emitMiddle := func() token.Token { return l.makeToken(middleKind, start) }
	haveText := func() bool { return l.offset > start.Offset }

	for {
		if l.eof() {
			return token.Token{}, l.errorf(f.start, "unterminated f-string literal (detected at line %d)", l.line)
		}
		if w := l.newlineWidth(); w > 0 {
			if f.qlen == 1 {
				return token.Token{}, l.errorf(f.start, "unterminated f-string literal (detected at line %d)", l.line)
			}
			l.consumeNewline()
			continue
		}
		c := l.ch()

		if c == f.quote {
			if inSpec {
				return token.Token{}, l.errorf(l.pos(), "f-string: expecting '}'")
			}
			if f.qlen == 3 && !(l.peek(1) == f.quote && l.peek(2) == f.quote) {
				l.advance(1) // lone quote char inside a triple-quoted f-string
				continue
			}
			if haveText() {
				return emitMiddle(), nil
			}
			l.advance(f.qlen)
			l.fstack = l.fstack[:len(l.fstack)-1]
			l.lineHasTokens = true
			return l.makeToken(endKind, start), nil
		}

		switch c {
		case '{':
			if !inSpec && l.peek(1) == '{' {
				// Escape: include the first brace, then skip the second.
				l.advance(1)
				tok := emitMiddle()
				l.advance(1)
				return tok, nil
			}
			if haveText() {
				return emitMiddle(), nil
			}
			l.advance(1)
			f.phases = append(f.phases, fPhase{kind: phaseExpr})
			l.lineHasTokens = true
			return l.makeToken(token.LBrace, start), nil
		case '}':
			if !inSpec {
				if l.peek(1) == '}' {
					// Escape: include the first brace, then skip the second.
					l.advance(1)
					tok := emitMiddle()
					l.advance(1)
					return tok, nil
				}
				return token.Token{}, l.errorf(l.pos(), "f-string: single '}' is not allowed")
			}
			// A format spec always ends with a MIDDLE, even an empty one.
			ph := &f.phases[len(f.phases)-1]
			if !ph.midEmitted {
				ph.midEmitted = true
				return emitMiddle(), nil
			}
			l.advance(1)
			f.phases = f.phases[:len(f.phases)-1]
			l.lineHasTokens = true
			return l.makeToken(token.RBrace, start), nil
		case '\\':
			if !f.raw && l.peek(1) == 'N' && l.peek(2) == '{' {
				// \N{CHAR NAME} is not a replacement field. CPython ends the
				// MIDDLE token right after it (with no gap).
				l.advance(3)
				for !l.eof() && l.ch() != '}' && l.newlineWidth() == 0 && l.ch() != f.quote {
					_, size := l.decodeRune()
					l.advance(size)
				}
				if l.ch() == '}' {
					l.advance(1)
				}
				return emitMiddle(), nil
			}
			l.advance(1)
			if w := l.newlineWidth(); w > 0 {
				// A backslash-escaped newline is a line continuation, even in
				// a single-quoted f-string (matches CPython).
				l.consumeNewline()
			} else if !l.eof() && l.ch() != '{' && l.ch() != '}' {
				// A backslash never escapes a brace: in `rf"\{x}"` the brace
				// still opens a replacement field, and `f"\{{"` is still a
				// doubled-brace escape.
				l.advance(1)
			}
		default:
			l.advance(1)
		}
	}
}

// --- operators, delimiters, brackets ---

func (l *Lexer) openBracket(c byte) {
	l.brackets = append(l.brackets, bracket{ch: c, pos: l.pos()})
	if _, ph := l.topFExpr(); ph != nil {
		ph.depth++
	}
}

var bracketPairs = map[byte]byte{')': '(', ']': '[', '}': '{'}

func (l *Lexer) closeBracket(c byte) error {
	if _, ph := l.topFExpr(); ph != nil && ph.depth == 0 {
		return l.errorf(l.pos(), "f-string: unmatched '%c'", c)
	}
	if len(l.brackets) == 0 {
		return l.errorf(l.pos(), "unmatched '%c'", c)
	}
	top := l.brackets[len(l.brackets)-1]
	if top.ch != bracketPairs[c] {
		return l.errorf(l.pos(), "closing parenthesis '%c' does not match opening parenthesis '%c' (line %d)",
			c, top.ch, top.pos.Line)
	}
	l.brackets = l.brackets[:len(l.brackets)-1]
	if _, ph := l.topFExpr(); ph != nil {
		ph.depth--
	}
	return nil
}

func (l *Lexer) lexOperator() (token.Token, error) {
	start := l.pos()
	c := l.ch()

	emit := func(kind token.Kind, width int) (token.Token, error) {
		l.advance(width)
		return l.makeToken(kind, start), nil
	}

	// three-char operators
	switch {
	case c == '*' && l.peek(1) == '*' && l.peek(2) == '=':
		return emit(token.DoubleStarEq, 3)
	case c == '/' && l.peek(1) == '/' && l.peek(2) == '=':
		return emit(token.DoubleSlashEq, 3)
	case c == '<' && l.peek(1) == '<' && l.peek(2) == '=':
		return emit(token.LShiftEq, 3)
	case c == '>' && l.peek(1) == '>' && l.peek(2) == '=':
		return emit(token.RShiftEq, 3)
	case c == '.' && l.peek(1) == '.' && l.peek(2) == '.':
		return emit(token.Ellipsis, 3)
	}

	next := l.peek(1)
	switch c {
	case '(', '[':
		l.openBracket(c)
		if c == '(' {
			return emit(token.LParen, 1)
		}
		return emit(token.LBracket, 1)
	case ')':
		if err := l.closeBracket(c); err != nil {
			return token.Token{}, err
		}
		return emit(token.RParen, 1)
	case ']':
		if err := l.closeBracket(c); err != nil {
			return token.Token{}, err
		}
		return emit(token.RBracket, 1)
	case '{':
		l.openBracket(c)
		return emit(token.LBrace, 1)
	case '}':
		if _, ph := l.topFExpr(); ph != nil && ph.depth == 0 {
			f := l.fstack[len(l.fstack)-1]
			f.phases = f.phases[:len(f.phases)-1]
			return emit(token.RBrace, 1)
		}
		if err := l.closeBracket(c); err != nil {
			return token.Token{}, err
		}
		return emit(token.RBrace, 1)
	case ':':
		if _, ph := l.topFExpr(); ph != nil && ph.depth == 0 {
			ph.kind = phaseSpec
			return emit(token.Colon, 1)
		}
		if next == '=' {
			return emit(token.ColonEq, 2)
		}
		return emit(token.Colon, 1)
	case '!':
		if next == '=' {
			return emit(token.NotEq, 2)
		}
		if _, ph := l.topFExpr(); ph != nil {
			return emit(token.Exclamation, 1)
		}
		return token.Token{}, l.errorf(start, "invalid character '!'")
	case ',':
		return emit(token.Comma, 1)
	case ';':
		return emit(token.Semi, 1)
	case '.':
		return emit(token.Dot, 1)
	case '~':
		return emit(token.Tilde, 1)
	case '=':
		if next == '=' {
			return emit(token.EqEq, 2)
		}
		return emit(token.Eq, 1)
	case '+':
		if next == '=' {
			return emit(token.PlusEq, 2)
		}
		return emit(token.Plus, 1)
	case '-':
		if next == '=' {
			return emit(token.MinusEq, 2)
		}
		if next == '>' {
			return emit(token.RArrow, 2)
		}
		return emit(token.Minus, 1)
	case '*':
		if next == '*' {
			return emit(token.DoubleStar, 2)
		}
		if next == '=' {
			return emit(token.StarEq, 2)
		}
		return emit(token.Star, 1)
	case '/':
		if next == '/' {
			return emit(token.DoubleSlash, 2)
		}
		if next == '=' {
			return emit(token.SlashEq, 2)
		}
		return emit(token.Slash, 1)
	case '%':
		if next == '=' {
			return emit(token.PercentEq, 2)
		}
		return emit(token.Percent, 1)
	case '@':
		if next == '=' {
			return emit(token.AtEq, 2)
		}
		return emit(token.At, 1)
	case '&':
		if next == '=' {
			return emit(token.AmperEq, 2)
		}
		return emit(token.Amper, 1)
	case '|':
		if next == '=' {
			return emit(token.VBarEq, 2)
		}
		return emit(token.VBar, 1)
	case '^':
		if next == '=' {
			return emit(token.CaretEq, 2)
		}
		return emit(token.Caret, 1)
	case '<':
		if next == '<' {
			return emit(token.LShift, 2)
		}
		if next == '=' {
			return emit(token.LtEq, 2)
		}
		return emit(token.Lt, 1)
	case '>':
		if next == '>' {
			return emit(token.RShift, 2)
		}
		if next == '=' {
			return emit(token.GtEq, 2)
		}
		return emit(token.Gt, 1)
	}
	if c < utf8.RuneSelf {
		return token.Token{}, l.errorf(start, "invalid character %q", rune(c))
	}
	r, _ := l.decodeRune()
	return token.Token{}, l.errorf(start, "invalid character %q (U+%04X)", r, r)
}
