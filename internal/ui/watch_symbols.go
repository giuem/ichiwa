package ui

// The touch player's SF Symbols, drawn with Lucide icons (ISC license)
// where the system has none: on iOS too, as MyGo's SF Symbols draw with
// AppKit.
func init() {
	const heart = `<path d="M19 14c1.49-1.46 3-3.21 3-5.5A5.5 5.5 0 0 0 16.5 3c-1.76 0-3 .5-4.5 2-1.5-1.5-2.74-2-4.5-2A5.5 5.5 0 0 0 2 8.5c0 2.3 1.5 4.05 3 5.5l7 7Z"`
	for name, svg := range map[string]string{
		"heart":                heart + `/>`,
		"heart.fill":           heart + ` fill="currentColor"/>`,
		"rectangle.stack.fill": `<rect width="18" height="13" x="3" y="8" rx="2" fill="currentColor"/><path d="M6 4h12"/>`,
		"text.bubble":          `<path d="M21 15a2 2 0 0 1-2 2H7l-4 4V5a2 2 0 0 1 2-2h14a2 2 0 0 1 2 2z"/><path d="M8 8h8"/><path d="M8 12h5"/>`,
		"rotate.right":         `<rect width="12" height="18" x="9" y="4" rx="2" transform="rotate(90 12 12)"/><path d="M4 9a8 8 0 0 1 8-6"/><path d="m11 1 1.5 2L10 4.5"/>`,
		"gobackward.10":        `<path d="M3 12a9 9 0 1 0 9-9 9.75 9.75 0 0 0-6.74 2.74L3 8"/><path d="M3 3v5h5"/><path d="M9.5 10v6"/><path d="M13 11.5a1.5 1.5 0 0 1 3 0v3a1.5 1.5 0 0 1-3 0z"/>`,
		"goforward.10":         `<path d="M21 12a9 9 0 1 1-9-9c2.52 0 4.93 1 6.74 2.74L21 8"/><path d="M21 3v5h-5"/><path d="M8.5 10v6"/><path d="M12 11.5a1.5 1.5 0 0 1 3 0v3a1.5 1.5 0 0 1-3 0z"/>`,
		"chevron.right":        `<path d="m9 18 6-6-6-6"/>`,
	} {
		if symbolFallbacks[name] == nil {
			symbolFallbacks[name] = lucide(svg)
		}
	}
}
