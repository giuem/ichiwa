package plugin

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// CleanText makes text of a third party fit to show on one line (§13):
// line breaks and control characters become spaces; invisible format
// characters (bidirectional controls, zero-width spaces, tag characters)
// go, but for the ZWJ and ZWNJ some scripts and emoji need; runs of
// spaces become one; and it is cut to max runes, "…" ending what is cut
// (0 for no limit).
func CleanText(s string, max int) string {
	if !utf8.ValidString(s) {
		s = strings.ToValidUTF8(s, "")
	}
	var b strings.Builder
	space := false
	n := 0
	for _, r := range s {
		switch {
		case r == '‌' || r == '‍':
		case unicode.IsControl(r) || unicode.IsSpace(r):
			r = ' '
		case unicode.Is(unicode.Cf, r), r >= 0xE0000 && r <= 0xE007F:
			continue
		}
		if r == ' ' {
			if space || n == 0 {
				continue
			}
			space = true
		} else {
			space = false
		}
		if max > 0 && n == max {
			out := strings.TrimRight(b.String(), " ")
			return out + "…"
		}
		b.WriteRune(r)
		n++
	}
	return strings.TrimRight(b.String(), " ")
}
