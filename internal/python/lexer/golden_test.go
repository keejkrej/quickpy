package lexer

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/keejkrej/quickpy/internal/python/token"
)

// goldenEntry mirrors one entry produced by tools/golden/gen.py.
type goldenEntry struct {
	Kind   string  `json:"kind"`
	String *string `json:"string"` // nil for merged FSTRING_MIDDLE runs
	Start  [2]int  `json:"start"`  // [line, byte col]
	End    [2]int  `json:"end"`
}

// cpythonNames maps grove token kinds to CPython exact_type names.
// All keyword kinds map to NAME (CPython tokenize does not distinguish).
var cpythonNames = map[token.Kind]string{
	token.EndMarker:     "ENDMARKER",
	token.Newline:       "NEWLINE",
	token.Indent:        "INDENT",
	token.Dedent:        "DEDENT",
	token.Name:          "NAME",
	token.Number:        "NUMBER",
	token.String:        "STRING",
	token.FStringStart:  "FSTRING_START",
	token.FStringMiddle: "FSTRING_MIDDLE",
	token.FStringEnd:    "FSTRING_END",
	token.TStringStart:  "TSTRING_START",
	token.TStringMiddle: "TSTRING_MIDDLE",
	token.TStringEnd:    "TSTRING_END",
	token.LParen:        "LPAR",
	token.RParen:        "RPAR",
	token.LBracket:      "LSQB",
	token.RBracket:      "RSQB",
	token.LBrace:        "LBRACE",
	token.RBrace:        "RBRACE",
	token.Comma:         "COMMA",
	token.Colon:         "COLON",
	token.Semi:          "SEMI",
	token.Dot:           "DOT",
	token.Ellipsis:      "ELLIPSIS",
	token.RArrow:        "RARROW",
	token.Eq:            "EQUAL",
	token.ColonEq:       "COLONEQUAL",
	token.Plus:          "PLUS",
	token.Minus:         "MINUS",
	token.Star:          "STAR",
	token.DoubleStar:    "DOUBLESTAR",
	token.Slash:         "SLASH",
	token.DoubleSlash:   "DOUBLESLASH",
	token.Percent:       "PERCENT",
	token.At:            "AT",
	token.Amper:         "AMPER",
	token.VBar:          "VBAR",
	token.Caret:         "CIRCUMFLEX",
	token.Tilde:         "TILDE",
	token.LShift:        "LEFTSHIFT",
	token.RShift:        "RIGHTSHIFT",
	token.Lt:            "LESS",
	token.Gt:            "GREATER",
	token.LtEq:          "LESSEQUAL",
	token.GtEq:          "GREATEREQUAL",
	token.EqEq:          "EQEQUAL",
	token.NotEq:         "NOTEQUAL",
	token.PlusEq:        "PLUSEQUAL",
	token.MinusEq:       "MINEQUAL",
	token.StarEq:        "STAREQUAL",
	token.DoubleStarEq:  "DOUBLESTAREQUAL",
	token.SlashEq:       "SLASHEQUAL",
	token.DoubleSlashEq: "DOUBLESLASHEQUAL",
	token.PercentEq:     "PERCENTEQUAL",
	token.AtEq:          "ATEQUAL",
	token.AmperEq:       "AMPEREQUAL",
	token.VBarEq:        "VBAREQUAL",
	token.CaretEq:       "CIRCUMFLEXEQUAL",
	token.LShiftEq:      "LEFTSHIFTEQUAL",
	token.RShiftEq:      "RIGHTSHIFTEQUAL",
	token.Exclamation:   "EXCLAMATION",
}

func cpythonName(k token.Kind) string {
	if k.IsKeyword() {
		return "NAME"
	}
	if name, ok := cpythonNames[k]; ok {
		return name
	}
	return k.String()
}

// TestGolden compares the lexer's output against token streams recorded from
// CPython's tokenize module. Regenerate with `make golden`.
//
// Set GROVE_CORPUS to a directory containing X.py/X.json pairs (as produced
// by tools/golden/gen.py) to check an additional corpus.
func TestGolden(t *testing.T) {
	srcs, err := filepath.Glob(filepath.Join("testdata", "src", "*.py"))
	if err != nil || len(srcs) == 0 {
		t.Fatalf("no golden source files found: %v", err)
	}
	goldenFor := func(srcPath string) string {
		name := strings.TrimSuffix(filepath.Base(srcPath), ".py")
		return filepath.Join("testdata", "golden", name+".json")
	}
	if corpus := os.Getenv("GROVE_CORPUS"); corpus != "" {
		extra, err := filepath.Glob(filepath.Join(corpus, "*.py"))
		if err != nil {
			t.Fatal(err)
		}
		srcs = append(srcs, extra...)
		prev := goldenFor
		goldenFor = func(srcPath string) string {
			if filepath.Dir(srcPath) == corpus {
				return strings.TrimSuffix(srcPath, ".py") + ".json"
			}
			return prev(srcPath)
		}
	}
	for _, srcPath := range srcs {
		name := strings.TrimSuffix(filepath.Base(srcPath), ".py")
		t.Run(name, func(t *testing.T) {
			goldenPath := goldenFor(srcPath)
			goldenBytes, err := os.ReadFile(goldenPath)
			if err != nil {
				t.Fatalf("missing golden file %s (run `make golden`): %v", goldenPath, err)
			}
			var want []goldenEntry
			if err := json.Unmarshal(goldenBytes, &want); err != nil {
				t.Fatalf("bad golden file %s: %v", goldenPath, err)
			}

			src, err := os.ReadFile(srcPath)
			if err != nil {
				t.Fatal(err)
			}
			toks, _, err := Tokenize(src)
			if err != nil {
				t.Fatalf("Tokenize failed: %v", err)
			}

			n := len(toks)
			if len(want) < n {
				n = len(want)
			}
			for i := 0; i < n; i++ {
				got, exp := toks[i], want[i]
				desc := fmt.Sprintf("token %d (near line %d)", i, exp.Start[0])
				if cpythonName(got.Kind) != exp.Kind {
					t.Fatalf("%s: kind = %s, want %s (lit %q)", desc, cpythonName(got.Kind), exp.Kind, got.Lit)
				}
				if exp.String != nil && got.Lit != *exp.String {
					t.Fatalf("%s [%s]: lit = %q, want %q", desc, exp.Kind, got.Lit, *exp.String)
				}
				if got.Span.Start.Line != exp.Start[0] || got.Span.Start.Col != exp.Start[1] {
					t.Fatalf("%s [%s %q]: start = %d:%d, want %d:%d",
						desc, exp.Kind, got.Lit,
						got.Span.Start.Line, got.Span.Start.Col, exp.Start[0], exp.Start[1])
				}
				if got.Span.End.Line != exp.End[0] || got.Span.End.Col != exp.End[1] {
					t.Fatalf("%s [%s %q]: end = %d:%d, want %d:%d",
						desc, exp.Kind, got.Lit,
						got.Span.End.Line, got.Span.End.Col, exp.End[0], exp.End[1])
				}
			}
			if len(toks) != len(want) {
				t.Fatalf("token count = %d, want %d", len(toks), len(want))
			}
		})
	}
}
