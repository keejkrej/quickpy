package parser

import (
	"errors"
	"fmt"
	"math/big"
	"strconv"
	"strings"

	"github.com/keejkrej/quickpy/internal/python/ast"
	"github.com/keejkrej/quickpy/internal/python/internal/unicodename"
	"github.com/keejkrej/quickpy/internal/python/token"
)

// constantFromNumber converts a NUMBER token into a Constant. Values follow
// CPython: int (int64, or *big.Int when it does not fit), float64, or
// complex128 for imaginary literals. Out-of-range float literals become
// ±Inf, as in CPython.
func (p *parser) constantFromNumber(t token.Token) (ast.Expr, error) {
	s := strings.ReplaceAll(t.Lit, "_", "")
	c := &ast.Constant{Base: ast.Base{Span: t.Span}, Raw: t.Lit}

	if last := s[len(s)-1]; last == 'j' || last == 'J' {
		v, err := parsePyFloat(s[:len(s)-1])
		if err != nil {
			return nil, p.errorf(t.Span.Start, "invalid imaginary literal")
		}
		c.Value = complex(0, v)
		return c, nil
	}

	if len(s) > 1 && s[0] == '0' {
		var base int
		switch s[1] {
		case 'x', 'X':
			base = 16
		case 'o', 'O':
			base = 8
		case 'b', 'B':
			base = 2
		}
		if base != 0 {
			digits := s[2:]
			if v, err := strconv.ParseInt(digits, base, 64); err == nil {
				c.Value = v
			} else {
				bi, ok := new(big.Int).SetString(digits, base)
				if !ok {
					return nil, p.errorf(t.Span.Start, "invalid integer literal")
				}
				c.Value = bi
			}
			return c, nil
		}
	}

	if strings.ContainsAny(s, ".eE") {
		v, err := parsePyFloat(s)
		if err != nil {
			return nil, p.errorf(t.Span.Start, "invalid float literal")
		}
		c.Value = v
		return c, nil
	}

	if v, err := strconv.ParseInt(s, 10, 64); err == nil {
		c.Value = v
	} else {
		bi, ok := new(big.Int).SetString(s, 10)
		if !ok {
			return nil, p.errorf(t.Span.Start, "invalid integer literal")
		}
		c.Value = bi
	}
	return c, nil
}

// parsePyFloat parses a Python float literal body (underscores already
// stripped). Overflow yields ±Inf like CPython's literal evaluation.
func parsePyFloat(s string) (float64, error) {
	// strconv rejects "5.e3"; normalize the empty fraction.
	if i := strings.IndexByte(s, '.'); i >= 0 && (i+1 == len(s) || !isDigitByte(s[i+1])) {
		s = s[:i+1] + "0" + s[i+1:]
	}
	if s == "" || s[0] == '.' {
		s = "0" + s
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil && !errors.Is(err, strconv.ErrRange) {
		return 0, err
	}
	return v, nil
}

func isDigitByte(c byte) bool { return '0' <= c && c <= '9' }

// splitStringLiteral splits a STRING (or FSTRING_START) token literal into
// its prefix, quote length, and body (empty for FSTRING_START).
func splitStringLiteral(lit string) (prefix, body string, qlen int) {
	i := strings.IndexAny(lit, `'"`)
	prefix = lit[:i]
	q := lit[i]
	qlen = 1
	if len(lit) >= i+3 && lit[i+1] == q && lit[i+2] == q {
		qlen = 3
	}
	if len(lit) >= i+2*qlen {
		body = lit[i+qlen : len(lit)-qlen]
	}
	return prefix, body, qlen
}

// appendCodePoint appends the UTF-8 encoding of r, permitting lone
// surrogates (WTF-8), which CPython allows in string literals via \u
// escapes.
func appendCodePoint(b []byte, r rune) []byte {
	switch {
	case r < 0x80:
		return append(b, byte(r))
	case r < 0x800:
		return append(b, byte(0xC0|r>>6), byte(0x80|r&0x3F))
	case r < 0x10000:
		return append(b, byte(0xE0|r>>12), byte(0x80|r>>6&0x3F), byte(0x80|r&0x3F))
	default:
		return append(b, byte(0xF0|r>>18), byte(0x80|r>>12&0x3F), byte(0x80|r>>6&0x3F), byte(0x80|r&0x3F))
	}
}

// decodeStr decodes the body of a str literal (or f-string middle text):
// universal-newline normalization always applies; escape sequences are
// processed unless raw is set. Invalid escape sequences are kept verbatim,
// as CPython does (with a warning we do not reproduce).
func decodeStr(s string, raw bool) (string, error) {
	if !strings.ContainsAny(s, "\\\r") {
		return s, nil
	}
	b := make([]byte, 0, len(s))
	i := 0
	for i < len(s) {
		c := s[i]
		if c == '\r' {
			b = append(b, '\n')
			i++
			if i < len(s) && s[i] == '\n' {
				i++
			}
			continue
		}
		if c != '\\' || raw {
			b = append(b, c)
			i++
			continue
		}
		i++ // backslash
		if i >= len(s) {
			b = append(b, '\\')
			break
		}
		e := s[i]
		i++
		switch e {
		case '\n':
			// line continuation
		case '\r':
			if i < len(s) && s[i] == '\n' {
				i++
			}
		case '\\', '\'', '"':
			b = append(b, e)
		case 'a':
			b = append(b, '\a')
		case 'b':
			b = append(b, '\b')
		case 'f':
			b = append(b, '\f')
		case 'n':
			b = append(b, '\n')
		case 'r':
			b = append(b, '\r')
		case 't':
			b = append(b, '\t')
		case 'v':
			b = append(b, '\v')
		case '0', '1', '2', '3', '4', '5', '6', '7':
			v := rune(e - '0')
			for n := 1; n < 3 && i < len(s) && s[i] >= '0' && s[i] <= '7'; n++ {
				v = v<<3 | rune(s[i]-'0')
				i++
			}
			b = appendCodePoint(b, v)
		case 'x':
			v, n := hexValue(s[i:], 2)
			if n < 2 {
				return "", fmt.Errorf("(unicode error) truncated \\xXX escape")
			}
			i += 2
			b = appendCodePoint(b, v)
		case 'u':
			v, n := hexValue(s[i:], 4)
			if n < 4 {
				return "", fmt.Errorf("(unicode error) truncated \\uXXXX escape")
			}
			i += 4
			b = appendCodePoint(b, v)
		case 'U':
			v, n := hexValue(s[i:], 8)
			if n < 8 {
				return "", fmt.Errorf("(unicode error) truncated \\UXXXXXXXX escape")
			}
			if v > 0x10FFFF {
				return "", fmt.Errorf("(unicode error) illegal Unicode character")
			}
			i += 8
			b = appendCodePoint(b, v)
		case 'N':
			if i >= len(s) || s[i] != '{' {
				return "", fmt.Errorf("(unicode error) malformed \\N character escape")
			}
			end := strings.IndexByte(s[i:], '}')
			if end < 0 {
				return "", fmt.Errorf("(unicode error) malformed \\N character escape")
			}
			name := s[i+1 : i+end]
			r, ok := unicodename.Lookup(name)
			if !ok {
				return "", fmt.Errorf("(unicode error) unknown Unicode character name %q", name)
			}
			i += end + 1
			b = appendCodePoint(b, r)
		default:
			// Invalid escape: keep the backslash and the character.
			b = append(b, '\\', e)
		}
	}
	return string(b), nil
}

// decodeBytes decodes the body of a bytes literal. \u, \U, and \N are not
// escape sequences in bytes literals; octal escapes wrap modulo 256 as in
// CPython. Non-ASCII characters are rejected.
func decodeBytes(s string, raw bool) ([]byte, error) {
	for j := 0; j < len(s); j++ {
		if s[j] >= 0x80 {
			return nil, fmt.Errorf("bytes can only contain ASCII literal characters")
		}
	}
	b := make([]byte, 0, len(s))
	i := 0
	for i < len(s) {
		c := s[i]
		if c == '\r' {
			b = append(b, '\n')
			i++
			if i < len(s) && s[i] == '\n' {
				i++
			}
			continue
		}
		if c != '\\' || raw {
			b = append(b, c)
			i++
			continue
		}
		i++
		if i >= len(s) {
			b = append(b, '\\')
			break
		}
		e := s[i]
		i++
		switch e {
		case '\n':
		case '\r':
			if i < len(s) && s[i] == '\n' {
				i++
			}
		case '\\', '\'', '"':
			b = append(b, e)
		case 'a':
			b = append(b, '\a')
		case 'b':
			b = append(b, '\b')
		case 'f':
			b = append(b, '\f')
		case 'n':
			b = append(b, '\n')
		case 'r':
			b = append(b, '\r')
		case 't':
			b = append(b, '\t')
		case 'v':
			b = append(b, '\v')
		case '0', '1', '2', '3', '4', '5', '6', '7':
			v := int(e - '0')
			for n := 1; n < 3 && i < len(s) && s[i] >= '0' && s[i] <= '7'; n++ {
				v = v<<3 | int(s[i]-'0')
				i++
			}
			b = append(b, byte(v))
		case 'x':
			v, n := hexValue(s[i:], 2)
			if n < 2 {
				return nil, fmt.Errorf("(value error) invalid \\x escape")
			}
			i += 2
			b = append(b, byte(v))
		default:
			b = append(b, '\\', e)
		}
	}
	return b, nil
}

// hexValue reads up to max hex digits from the front of s, returning the
// value and the number of digits consumed.
func hexValue(s string, max int) (rune, int) {
	var v rune
	n := 0
	for n < max && n < len(s) {
		c := s[n]
		switch {
		case c >= '0' && c <= '9':
			v = v<<4 | rune(c-'0')
		case c >= 'a' && c <= 'f':
			v = v<<4 | rune(c-'a'+10)
		case c >= 'A' && c <= 'F':
			v = v<<4 | rune(c-'A'+10)
		default:
			return v, n
		}
		n++
	}
	return v, n
}
