package model

import (
	"fmt"
	"unicode/utf8"
)

// RFC 3492 punycode, encode direction only: this file implements just the
// label→xn-- conversion DomainKey needs. The golang.org/x/net/idna package
// would do the same job, but it pulls golang.org/x/text into the dependency
// set, which this repository's constraint (standard library plus the two
// declared modules) excludes, so the encoder lives here instead. Correctness
// is pinned by differential tests against the idna implementation.
//
// All arithmetic uses int64: intermediate deltas grow on the order of
// maxRune × label length, which overflows 32-bit int on 32-bit platforms for
// long labels.

const (
	punyBase        = 36
	punyTMin        = 1
	punyTMax        = 26
	punySkew        = 38
	punyDamp        = 700
	punyInitialBias = 72
	punyInitialN    = 0x80
	maxPunyLabel    = 4096
)

// ToPunycodeLabel encodes one domain label as "xn--" + punycode. Pure-ASCII
// labels must not be passed here — DomainKey only routes labels containing
// non-ASCII characters, because an all-basic label would gain a spurious
// delimiter. The length cap keeps the delta arithmetic far from overflow;
// the 63-character label check afterwards applies to the encoded form.
func ToPunycodeLabel(label string) (string, error) {
	if utf8.RuneCountInString(label) > maxPunyLabel {
		return "", fmt.Errorf("标签过长，无法转 punycode")
	}
	ace, err := punycodeEncode(label)
	if err != nil {
		return "", err
	}
	return "xn--" + ace, nil
}

func punyAdapt(delta, numpoints int64, first bool) int64 {
	if first {
		delta /= punyDamp
	} else {
		delta /= 2
	}
	delta += delta / numpoints
	k := int64(0)
	for delta > ((punyBase-punyTMin)*punyTMax)/2 {
		delta /= punyBase - punyTMin
		k += punyBase
	}
	return k + ((punyBase-punyTMin+1)*delta)/(delta+punySkew)
}

func punyDigit(d int64) byte {
	if d < 26 {
		return byte('a' + d)
	}
	return byte('0' + d - 26)
}

func punycodeEncode(s string) (string, error) {
	runes := []rune(s)
	n := int64(punyInitialN)
	var delta, bias int64 = 0, punyInitialBias
	var out []byte
	for _, r := range runes {
		if r < punyInitialN {
			out = append(out, byte(r))
		}
	}
	b, h := int64(len(out)), int64(len(out))
	if b > 0 {
		out = append(out, '-')
	}
	for h < int64(len(runes)) {
		m := int64(utf8.MaxRune) + 1
		for _, r := range runes {
			if int64(r) >= n && int64(r) < m {
				m = int64(r)
			}
		}
		if m > utf8.MaxRune {
			return "", fmt.Errorf("punycode：无待编码码点")
		}
		delta += (m - n) * (h + 1)
		n = m
		for _, r := range runes {
			rc := int64(r)
			if rc < n {
				delta++
				continue
			}
			if rc > n {
				continue
			}
			q := delta
			for k := int64(punyBase); ; k += punyBase {
				t := k - bias
				if k <= bias {
					t = punyTMin
				} else if k >= bias+punyTMax {
					t = punyTMax
				}
				if q < t {
					break
				}
				out = append(out, punyDigit(t+(q-t)%(punyBase-t)))
				q = (q - t) / (punyBase - t)
			}
			out = append(out, punyDigit(q))
			bias = punyAdapt(delta, h+1, h == b)
			delta = 0
			h++
		}
		delta++
		n++
	}
	return string(out), nil
}
