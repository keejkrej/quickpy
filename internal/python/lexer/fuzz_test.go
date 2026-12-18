package lexer

import (
	"os"
	"path/filepath"
	"testing"
)

func FuzzTokenize(f *testing.F) {
	seeds, err := filepath.Glob(filepath.Join("testdata", "src", "*.py"))
	if err != nil || len(seeds) == 0 {
		f.Fatal("no lexer corpus files")
	}
	for _, path := range seeds {
		src, err := os.ReadFile(path)
		if err != nil {
			f.Fatal(err)
		}
		f.Add(src)
	}
	for _, src := range [][]byte{
		{},
		{0xff},
		[]byte("(\n"),
		[]byte("f'{x:{y}}'"),
		[]byte("\tif True:\n        pass\n"),
	} {
		f.Add(src)
	}

	f.Fuzz(func(t *testing.T, src []byte) {
		_, _, _ = Tokenize(src)
	})
}
