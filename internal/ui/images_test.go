package ui

import "testing"

// An image is kept by its source and its whole URL: a {size} in the
// query keeps each size apart, as does any other query and each source.
func TestPosterKey(t *testing.T) {
	p := &Posters{scale: 2}
	sized := "https://img.example/c.jpg?w={size}"
	small := posterKey("a", p.sized(sized, 50))
	large := posterKey("a", p.sized(sized, 240))
	if small == large {
		t.Errorf("two sizes share %q", small)
	}
	if small != "a\x00https://img.example/c.jpg?w=160" { // 50 points, at 2x, to the next size
		t.Errorf("key = %q", small)
	}
	if posterKey("a", "https://img.example/i?id=1") == posterKey("a", "https://img.example/i?id=2") {
		t.Error("images told apart by their query share a key")
	}
	if posterKey("a", "https://img.example/c.jpg") == posterKey("b", "https://img.example/c.jpg") {
		t.Error("two sources share a key")
	}
}
