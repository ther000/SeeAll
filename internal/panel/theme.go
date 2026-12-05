package panel

import (
	"github.com/egoist/mygo/ui"

	"seeall/internal/core"
)

// Unified layout scale shared across the dashboard, detail drill-down views,
// and settings page so every screen aligns on the exact same vertical rails
// and corner geometry.
const (
	// Gutter is the horizontal margin between the window edge and page content.
	Gutter = 16
	// CardGap is the vertical and horizontal spacing between sibling cards.
	CardGap = 10
	// cardPadX and cardPadY are the inner padding of grouped section cards.
	cardPadX, cardPadY = 14, 13
	// cardRadius matches dashCardR so dashboard, detail, and settings share one
	// unmistakable architectural silhouette.
	cardRadius    = 16
	controlRadius = 10
	// controlW matches ui.Select's default width (35 * Theme.Spacing = 140) so
	// text inputs and dropdowns end cleanly on the same inner edge.
	controlW = 140
)

// palette carries the settings page's surface and semantic tokens, derived
// directly from dash so settings and dashboard are two faces of one system.
type palette struct {
	*ui.Theme

	Card       ui.Color
	CardTop    ui.Color
	CardBottom ui.Color
	CardBorder ui.Color
	Well       ui.Color
	WellBorder ui.Color
	Glint      ui.Color
	Shadow     ui.Color

	OK       ui.Color
	Warn     ui.Color
	Critical ui.Color
	Offline  ui.Color
	Track    ui.Color
}

// severityColor colors a reading by its severity tier.
func (p palette) severityColor(s core.Severity) ui.Color {
	switch s {
	case core.SeverityOK:
		return p.OK
	case core.SeverityWarn:
		return p.Warn
	case core.SeverityCritical:
		return p.Critical
	case core.SeverityOffline:
		return p.Offline
	case core.SeverityInfo:
		return p.Accent
	default:
		return p.Text
	}
}

// card renders an elevated primary surface (L1) with subtle top-lit sheen,
// crisp 1px rim, inner top specular glint, and soft grounding shadow.
func card(c *ui.Context, p palette) ui.Element {
	return ui.Column(c).Padding(cardPadY, cardPadX).Gap(10).Radius(cardRadius).
		Gradient(p.CardTop, p.CardBottom, 180).
		Border(1, p.CardBorder).
		InsetShadow(0, 1, 0, 0, p.Glint).
		Shadow(0, 3, 12, 0, p.Shadow)
}

// label renders a crisp section heading inside a settings card.
func label(c *ui.Context, p palette, text string) ui.Element {
	return ui.Text(c, text).FontSize(11.5).FontWeight(600).LetterSpacing(0.3).
		TextColor(p.TextMuted).NoWrap()
}

// hline is a recessed hairline divider between sibling rows inside a card.
func hline(c *ui.Context, p palette) ui.Element {
	return ui.Box(c).Height(1).MarginY(1).Background(p.WellBorder)
}
