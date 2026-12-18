package parser

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"
)

// splitChunks splits an expression corpus file on lines consisting of
// "#---" (mirroring tools/golden/gen_ast.py). Blank chunks are dropped.
func splitChunks(src string) []string {
	var chunks []string
	var cur strings.Builder
	rest := src
	for len(rest) > 0 {
		line := rest
		if i := strings.IndexByte(rest, '\n'); i >= 0 {
			line, rest = rest[:i+1], rest[i+1:]
		} else {
			rest = ""
		}
		if strings.TrimRight(line, "\r\n") == "#---" {
			chunks = append(chunks, cur.String())
			cur.Reset()
		} else {
			cur.WriteString(line)
		}
	}
	chunks = append(chunks, cur.String())
	out := chunks[:0]
	for _, c := range chunks {
		if strings.TrimSpace(c) != "" {
			out = append(out, c)
		}
	}
	return out
}

// normalizeJSON round-trips v through encoding/json so that numeric types
// match a tree unmarshaled from the golden file.
func normalizeJSON(t *testing.T, v any) any {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	var out any
	if err := json.Unmarshal(b, &out); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	return out
}

func indentJSON(t *testing.T, v any) string {
	t.Helper()
	b, err := json.MarshalIndent(v, "", " ")
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	return string(b)
}

// firstDiff describes the first difference between two normalized JSON
// trees, as a node path plus the differing values (whole-module dumps are
// too large to eyeball).
func firstDiff(got, want any) string {
	if s, ok := diffWalk("$", got, want); ok {
		return s
	}
	return "no difference"
}

func diffWalk(path string, got, want any) (string, bool) {
	switch g := got.(type) {
	case map[string]any:
		w, ok := want.(map[string]any)
		if !ok {
			return fmt.Sprintf("%s: got object, want %v", path, want), true
		}
		if t, ok := g["_type"].(string); ok {
			if ln, ok := g["lineno"]; ok {
				path += fmt.Sprintf("/%s@%v:%v", t, ln, g["col_offset"])
			} else {
				path += "/" + t
			}
		}
		keys := make([]string, 0, len(g))
		for k := range g {
			keys = append(keys, k)
		}
		for k := range w {
			if _, ok := g[k]; !ok {
				keys = append(keys, k)
			}
		}
		sort.Strings(keys)
		for _, k := range keys {
			gv, gok := g[k]
			wv, wok := w[k]
			if !gok {
				return fmt.Sprintf("%s: missing field %q (want %v)", path, k, wv), true
			}
			if !wok {
				return fmt.Sprintf("%s: extra field %q (got %v)", path, k, gv), true
			}
			if s, ok := diffWalk(path+"."+k, gv, wv); ok {
				return s, true
			}
		}
		return "", false
	case []any:
		w, ok := want.([]any)
		if !ok {
			return fmt.Sprintf("%s: got array, want %v", path, want), true
		}
		n := len(g)
		if len(w) < n {
			n = len(w)
		}
		for i := 0; i < n; i++ {
			if s, ok := diffWalk(fmt.Sprintf("%s[%d]", path, i), g[i], w[i]); ok {
				return s, true
			}
		}
		if len(g) != len(w) {
			return fmt.Sprintf("%s: length %d, want %d", path, len(g), len(w)), true
		}
		return "", false
	default:
		if !reflect.DeepEqual(got, want) {
			return fmt.Sprintf("%s: got %#v, want %#v", path, got, want), true
		}
		return "", false
	}
}

// TestGoldenASTExecCorpus checks Parse against a full-file corpus produced
// by tools/golden/gen_corpus.py (e.g. the CPython 3.13 stdlib). Set
// GROVE_AST_CORPUS_EXEC to the corpus directory; the test walks all .py
// files recursively and expects a sibling .json for each.
func TestGoldenASTExecCorpus(t *testing.T) {
	corpus := os.Getenv("GROVE_AST_CORPUS_EXEC")
	if corpus == "" {
		t.Skip("GROVE_AST_CORPUS_EXEC not set")
	}
	var files []string
	err := filepath.WalkDir(corpus, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() && strings.HasSuffix(path, ".py") {
			files = append(files, path)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(files) == 0 {
		t.Fatalf("no .py files under %s", corpus)
	}
	for _, srcPath := range files {
		rel, err := filepath.Rel(corpus, srcPath)
		if err != nil {
			rel = srcPath
		}
		t.Run(rel, func(t *testing.T) {
			goldenBytes, err := os.ReadFile(strings.TrimSuffix(srcPath, ".py") + ".json")
			if err != nil {
				t.Fatalf("missing golden file (run tools/golden/gen_corpus.py): %v", err)
			}
			var want any
			if err := json.Unmarshal(goldenBytes, &want); err != nil {
				t.Fatalf("bad golden file: %v", err)
			}
			src, err := os.ReadFile(srcPath)
			if err != nil {
				t.Fatal(err)
			}
			m, err := Parse(src)
			if err != nil {
				t.Fatalf("Parse failed: %v", err)
			}
			got := normalizeJSON(t, moduleJSON(m))
			if !reflect.DeepEqual(got, want) {
				t.Errorf("AST mismatch: %s", firstDiff(got, want))
			}
		})
	}
}

// TestGoldenAST compares parser output against ASTs recorded from CPython's
// ast.parse. Files named stmts_*.py hold statement chunks checked against
// Parse (mode="exec"); all others hold expression chunks checked against
// ParseExpr (mode="eval"). Regenerate with `make golden-ast`.
//
// Set GROVE_AST_CORPUS to a directory of X.py/X.json pairs (as produced by
// tools/golden/gen_ast.py) to check an additional expression corpus.
func TestGoldenAST(t *testing.T) {
	srcs, err := filepath.Glob(filepath.Join("testdata", "src", "*.py"))
	if err != nil || len(srcs) == 0 {
		t.Fatalf("no golden source files found: %v", err)
	}
	goldenFor := func(srcPath string) string {
		name := strings.TrimSuffix(filepath.Base(srcPath), ".py")
		return filepath.Join("testdata", "golden", name+".json")
	}
	if corpus := os.Getenv("GROVE_AST_CORPUS"); corpus != "" {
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
			goldenBytes, err := os.ReadFile(goldenFor(srcPath))
			if err != nil {
				t.Fatalf("missing golden file (run `make golden-ast`): %v", err)
			}
			var want []any
			if err := json.Unmarshal(goldenBytes, &want); err != nil {
				t.Fatalf("bad golden file: %v", err)
			}
			src, err := os.ReadFile(srcPath)
			if err != nil {
				t.Fatal(err)
			}
			chunks := splitChunks(string(src))
			if len(chunks) != len(want) {
				t.Fatalf("chunk count = %d, golden has %d entries", len(chunks), len(want))
			}
			exec := strings.HasPrefix(name, "stmts_")
			for i, chunk := range chunks {
				var tree any
				if exec {
					m, err := Parse([]byte(chunk))
					if err != nil {
						t.Errorf("chunk %d: Parse failed: %v\nsource:\n%s", i, err, chunk)
						continue
					}
					tree = moduleJSON(m)
				} else {
					e, err := ParseExpr([]byte(chunk))
					if err != nil {
						t.Errorf("chunk %d: ParseExpr failed: %v\nsource:\n%s", i, err, chunk)
						continue
					}
					tree = exprJSON(e)
				}
				got := normalizeJSON(t, tree)
				if !reflect.DeepEqual(got, want[i]) {
					t.Errorf("chunk %d: AST mismatch (%s)\nsource:\n%s\ngot:\n%s\nwant:\n%s",
						i, firstDiff(got, want[i]), chunk, indentJSON(t, got), indentJSON(t, want[i]))
				}
			}
		})
	}
}
