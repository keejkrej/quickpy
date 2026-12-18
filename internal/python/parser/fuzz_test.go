package parser

import (
	"os"
	"path/filepath"
	"testing"
)

func FuzzParse(f *testing.F) {
	seeds, err := filepath.Glob(filepath.Join("testdata", "src", "*.py"))
	if err != nil || len(seeds) == 0 {
		f.Fatal("no parser corpus files")
	}
	for _, path := range seeds {
		src, err := os.ReadFile(path)
		if err != nil {
			f.Fatal(err)
		}
		for _, chunk := range splitChunks(string(src)) {
			f.Add([]byte(chunk))
		}
	}
	for _, src := range [][]byte{
		{},
		{0xff},
		[]byte("(\n"),
		[]byte("if True:\n    pass\n"),
		[]byte("f'{x:{y}}'"),
	} {
		f.Add(src)
	}

	f.Fuzz(func(t *testing.T, src []byte) {
		_, _ = Parse(src)
		_, _ = ParseExpr(src)
	})
}
