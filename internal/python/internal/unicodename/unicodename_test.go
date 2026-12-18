package unicodename

import "testing"

func TestLookup(t *testing.T) {
	cases := []struct {
		name string
		want rune
		ok   bool
	}{
		{"BULLET", 0x2022, true},
		{"bullet", 0x2022, true},
		{"Greek Small Letter Alpha", 0x03B1, true},
		{"LINE FEED", 0x000A, true}, // control alias
		{"LF", 0x000A, true},        // abbreviation alias
		{"NUL", 0x0000, true},
		{"SHY", 0x00AD, true},
		{"LATIN SMALL LETTER GHA", 0x01A3, true}, // correction alias
		{"GRINNING FACE", 0x1F600, true},
		{"EGYPTIAN HIEROGLYPH A001", 0x13000, true},
		{"TANGUT COMPONENT-001", 0x18800, true},
		{"HANGUL SYLLABLE GAG", 0xAC01, true},
		{"HANGUL SYLLABLE A", 0xC544, true},
		{"hangul syllable ssweolm", 0xC48A, true},
		{"HANGUL SYLLABLE HIH", 0xD7A3, true},
		{"CJK UNIFIED IDEOGRAPH-4E00", 0x4E00, true},
		{"cjk unified ideograph-4e00", 0x4E00, true},
		{"CJK UNIFIED IDEOGRAPH-20000", 0x20000, true},
		{"CJK COMPATIBILITY IDEOGRAPH-F900", 0xF900, true},
		{"KHITAN SMALL SCRIPT CHARACTER-18B00", 0x18B00, true},

		{"", 0, false},
		{"NO SUCH NAME ZZZ", 0, false},
		{"KEYCAP DIGIT ZERO", 0, false},           // named sequence: excluded
		{"TANGUT IDEOGRAPH-17000", 0, false},      // not in CPython 3.13 either
		{"CJK UNIFIED IDEOGRAPH-04E00", 0, false}, /* non-canonical hex */
		{"CJK UNIFIED IDEOGRAPH-18B00", 0, false}, // wrong prefix for range
		{"CJK UNIFIED IDEOGRAPH-4DFF", 0, false},  // gap between ranges
		{"HANGUL SYLLABLE QQQ", 0, false},
		{"HANGUL SYLLABLE", 0, false},
		// Only ASCII case-folds: U+017F LONG S must not fold to 'S'
		// (CPython rejects non-ASCII in \N{...} names).
		{"LATIN SMALL LETTER LONG ſ", 0, false},
		{"BULLET̀", 0, false},
	}
	for _, c := range cases {
		got, ok := Lookup(c.name)
		if ok != c.ok || (ok && got != c.want) {
			t.Errorf("Lookup(%q) = %#x, %v; want %#x, %v", c.name, got, ok, c.want, c.ok)
		}
	}
}

// TestHangulExhaustive checks the syllable-name composition round-trips for
// every Hangul syllable: compose the canonical name from the jamo tables and
// resolve it back.
func TestHangulExhaustive(t *testing.T) {
	for cp := rune(0xAC00); cp <= 0xD7A3; cp++ {
		s := int(cp - 0xAC00)
		name := "HANGUL SYLLABLE " + hangulL[s/588] + hangulV[(s%588)/28] + hangulT[s%28]
		got, ok := Lookup(name)
		if !ok || got != cp {
			t.Fatalf("Lookup(%q) = %#x, %v; want %#x", name, got, ok, cp)
		}
	}
}
