package ui

import "github.com/egoist/mygo/ui"

// The tab bar's symbols, which the systems without SF Symbols draw from
// these instead (symbolFallbacks): Lucide icons (ISC license) adjusted to
// match. They live here, and not with the others, to keep the bar's own
// files together.
func init() {
	for name, svg := range map[string]*ui.SVG{
		"house.fill":                 filled(`<path d="M12.9 2.8a1.4 1.4 0 0 0-1.8 0L2.6 10a1 1 0 0 0 1.3 1.6l.6-.5V20a1.6 1.6 0 0 0 1.6 1.6H10V16a1 1 0 0 1 1-1h2a1 1 0 0 1 1 1v5.6h3.9a1.6 1.6 0 0 0 1.6-1.6v-8.9l.6.5a1 1 0 0 0 1.3-1.6z"/>`),
		"heart.fill":                 filled(`<path d="M12 21.2c-.3 0-.6-.1-.8-.3C5.4 16.3 2 13 2 8.6A5.4 5.4 0 0 1 7.4 3.2c1.9 0 3.5.9 4.6 2.4a5.6 5.6 0 0 1 4.6-2.4A5.4 5.4 0 0 1 22 8.6c0 4.4-3.4 7.7-9.2 12.3-.2.2-.5.3-.8.3z"/>`),
		"clock.fill":                 filled(`<path fill-rule="evenodd" d="M12 2a10 10 0 1 1 0 20 10 10 0 0 1 0-20zm0 4.2a1 1 0 0 0-1 1V12c0 .3.1.6.4.8l3.4 2.6a1 1 0 1 0 1.2-1.6L13 11.5V7.2a1 1 0 0 0-1-1z"/>`),
		"puzzlepiece.extension.fill": filled(`<path d="M15.39 4.39a1 1 0 0 0 1.68-.474 2.5 2.5 0 1 1 3.014 3.015 1 1 0 0 0-.474 1.68l1.683 1.682a2.414 2.414 0 0 1 0 3.414L19.61 15.39a1 1 0 0 1-1.68-.474 2.5 2.5 0 1 0-3.014 3.015 1 1 0 0 1 .474 1.68l-1.683 1.682a2.414 2.414 0 0 1-3.414 0L8.61 19.61a1 1 0 0 0-1.68.474 2.5 2.5 0 1 1-3.014-3.015 1 1 0 0 0 .474-1.68l-1.683-1.682a2.414 2.414 0 0 1 0-3.414L4.39 8.61a1 1 0 0 1 1.68.474 2.5 2.5 0 1 0 3.014-3.015 1 1 0 0 1-.474-1.68l1.683-1.682a2.414 2.414 0 0 1 3.414 0z"/>`),
		"magnifyingglass":            lucide(`<circle cx="10.5" cy="10.5" r="7"/><path d="m21 21-5.5-5.5"/>`),
	} {
		symbolFallbacks[name] = svg
	}
}
