package plugin

import "github.com/giuem/ichiwa/internal/source"

// CleanText is source.CleanText: text of a third party made fit to show
// on one line, cut to max runes.
func CleanText(s string, max int) string { return source.CleanText(s, max) }
