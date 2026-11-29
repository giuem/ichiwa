package source

import (
	"math"
	"net/url"
	"strconv"
	"strings"
)

// Image sizes (§6): the width that replaces {size} in an image URL is a
// multiple of ImageSizeStep, at most MaxImageSize pixels.
const (
	ImageSizeStep = 80
	MaxImageSize  = 1600
)

// ImagePixels is the width in pixels to ask for an image shown width
// points wide on a screen of the given scale: rounded up to a multiple of
// ImageSizeStep, at least one step and at most MaxImageSize.
func ImagePixels(width, scale float64) int {
	if !(scale > 0) || math.IsInf(scale, 0) {
		scale = 1
	}
	px := width * scale
	if !(px > 0) || math.IsInf(px, 0) {
		return ImageSizeStep
	}
	n := int(math.Ceil(px/ImageSizeStep)) * ImageSizeStep
	return min(max(n, ImageSizeStep), MaxImageSize)
}

// HasImageSize reports whether the image URL raw has a {size} for the
// host to fill in.
func HasImageSize(raw string) bool {
	return strings.Contains(raw, "{size}") || strings.Contains(strings.ToLower(raw), "%7bsize%7d")
}

// SizedImage fills in the {size} of the image URL raw with px, in its
// path and query: as the plugin wrote it, or as URL wrote it in a query
// (%7Bsize%7D, in either case). A URL without one comes back as it is.
func SizedImage(raw string, px int) string {
	if !HasImageSize(raw) {
		return raw
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return raw
	}
	n := strconv.Itoa(px)
	path := fillSize(u.EscapedPath(), n)
	q := fillSize(u.RawQuery, n)
	out := u.Scheme + "://" + u.Host + path
	if q != "" || u.ForceQuery {
		out += "?" + q
	}
	if u.Fragment != "" {
		out += "#" + u.EscapedFragment()
	}
	return out
}

func fillSize(s, n string) string {
	s = strings.ReplaceAll(s, "{size}", n)
	for {
		i := strings.Index(strings.ToLower(s), "%7bsize%7d")
		if i < 0 {
			return s
		}
		s = s[:i] + n + s[i+len("%7bsize%7d"):]
	}
}
