package source

import "testing"

func TestImagePixels(t *testing.T) {
	for _, c := range []struct {
		w, scale float64
		want     int
	}{
		{240, 2, 480}, {240, 1, 240}, {150, 2, 320}, {1, 1, 80}, {0, 2, 80}, {-5, 2, 80},
		{2000, 2, 1600}, {800, 1, 800}, {801, 1, 880}, {44, 3, 160}, {240, 0, 240},
	} {
		if got := ImagePixels(c.w, c.scale); got != c.want {
			t.Errorf("ImagePixels(%v, %v) = %d, want %d", c.w, c.scale, got, c.want)
		}
	}
}

func TestSizedImage(t *testing.T) {
	for raw, want := range map[string]string{
		"https://img.example.com/cover.jpg?w={size}":              "https://img.example.com/cover.jpg?w=480",
		"https://img.example.com/{size}/cover.jpg":                "https://img.example.com/480/cover.jpg",
		"https://img.example.com/%7Bsize%7D/cover.jpg":            "https://img.example.com/480/cover.jpg",
		"https://img.example.com/c.jpg?w=%7bsize%7d&h=%7Bsize%7D": "https://img.example.com/c.jpg?w=480&h=480",
		"https://img.example.com/c.jpg?w=300":                     "https://img.example.com/c.jpg?w=300",
		"https://img.example.com/c.jpg#{size}":                    "https://img.example.com/c.jpg#%7Bsize%7D", // not in a fragment
		"https://img.example.com/{size}/c.jpg?x=1#f":              "https://img.example.com/480/c.jpg?x=1#f",
	} {
		if got := SizedImage(raw, 480); got != want {
			t.Errorf("SizedImage(%q) = %q, want %q", raw, got, want)
		}
	}
}
