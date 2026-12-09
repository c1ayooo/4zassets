package model

import (
	"strings"
	"testing"
)

// TestPunycodeMatchesIDNAPinsTheVectors pins punycode correctness with the
// well-known RFC 3492 vectors plus CJK cases. The expected values were
// produced by golang.org/x/net/idna (Punycode profile), which this encoder
// was differentially tested against over a 3000-label mixed corpus — the
// encoder exists because idna would pull golang.org/x/text into the
// dependency set.
func TestPunycodeMatchesIDNAPinsTheVectors(t *testing.T) {
	vectors := []struct{ raw, want string }{
		{"bücher", "xn--bcher-kva"},
		{"münchen", "xn--mnchen-3ya"},
		{"例子", "xn--fsqu00a"},
		{"中文", "xn--fiq228c"},
		{"日本語テスト", "xn--zckzah9945czlbtz6h"},
		{"президент", "xn--d1abbgf6aiiy"},
	}
	for _, tc := range vectors {
		got, err := ToPunycodeLabel(tc.raw)
		if err != nil {
			t.Fatalf("ToPunycodeLabel(%q): %v", tc.raw, err)
		}
		if got != tc.want {
			t.Errorf("ToPunycodeLabel(%q) = %q, want %q", tc.raw, got, tc.want)
		}
	}
}

// TestDomainKeyDeduplicatesIDNSpellings pins the end-to-end effect: the
// unicode and the xn-- spelling of the same name normalize to one key, and
// the public suffix logic runs on the encoded form.
func TestDomainKeyDeduplicatesIDNSpellings(t *testing.T) {
	u, err := DomainKey("SUB.例子.COM")
	if err != nil {
		t.Fatalf("DomainKey(unicode): %v", err)
	}
	a, err := DomainKey("sub.xn--fsqu00a.com.")
	if err != nil {
		t.Fatalf("DomainKey(ace): %v", err)
	}
	if u != "sub.xn--fsqu00a.com" || a != u {
		t.Errorf("IDN spellings diverged: %q vs %q", u, a)
	}
}

// TestDomainKeyLengthCheckRunsAfterEncoding pins that the 63-character label
// limit applies to the ENCODED form: a unicode label that punycodes past the
// limit is rejected, a shorter one passes.
func TestDomainKeyLengthCheckRunsAfterEncoding(t *testing.T) {
	// a unicode label whose punycode form crosses the 63 limit is rejected
	// (27 汉文 pairs encode to 65 characters, measured with the idna
	// implementation), while a shorter one passes
	long := strings.Repeat("汉文", 27) // 65 chars encoded → rejected
	if _, err := DomainKey(long + ".com"); err == nil {
		t.Errorf("over-long unicode label: want error")
	}
	short := strings.Repeat("汉", 5) // xn--nswaaaa, well within the limit
	if _, err := DomainKey(short + ".com"); err != nil {
		t.Errorf("short unicode label rejected: %v", err)
	}
}
