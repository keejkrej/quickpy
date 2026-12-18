package lexer

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/keejkrej/quickpy/internal/python/token"
)

// benchSource builds a large input by concatenating the sample files
// repeatedly (each sample is a self-contained module).
func benchSource(b *testing.B, repeats int) []byte {
	b.Helper()
	srcs, err := filepath.Glob(filepath.Join("testdata", "src", "*.py"))
	if err != nil || len(srcs) == 0 {
		b.Fatalf("no sample files: %v", err)
	}
	var buf bytes.Buffer
	for i := 0; i < repeats; i++ {
		for _, path := range srcs {
			data, err := os.ReadFile(path)
			if err != nil {
				b.Fatal(err)
			}
			buf.Write(data)
		}
	}
	return buf.Bytes()
}

func BenchmarkTokenize(b *testing.B) {
	src := benchSource(b, 20)
	lines := bytes.Count(src, []byte{'\n'})
	b.SetBytes(int64(len(src)))
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		l, err := New(src)
		if err != nil {
			b.Fatal(err)
		}
		for {
			tok, err := l.Next()
			if err != nil {
				b.Fatal(err)
			}
			if tok.Kind == token.EndMarker {
				break
			}
		}
	}
	b.ReportMetric(float64(lines)*float64(b.N)/b.Elapsed().Seconds(), "lines/s")
}
