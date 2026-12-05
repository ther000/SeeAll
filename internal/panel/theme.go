package panel

import (
	"github.com/egoist/mygo/ui"

	"seeall/internal/core"
)

// Unified Apple-native layout scale shared across dashboard, detail views, and
// settings so every screen sits on the exact same vertical rails and softness.
const (
	// Gutter is the horizontal margin between the window edge and content.
	Gutter = 16
	// CardGap is the vertical breathing room between grouped sections.
	CardGap = 11
	// cardPadX and cardPadY are the inner padding of grouped cards.
	cardPadX, cardPadY = 16, 12
	// cardRadius is the smooth macOS/iOS grouped card corner radius.
	cardRadius    = 16
	controlRadius = 9
	// controlW matches ui.Select's default width (35 * Theme.Spacing = 140).
	controlW = 140
)

// palette carries the settings page's surface and semantic tokens derived
// directly from the active light or dark dash theme.
type palette struct {
	*ui.Theme

	Card        ui.Color
	CardBorder  ui.Color
	Well        ui.Color
	Hairline    ui.Color
	Shadow      ui.Color
	RowHover    ui.Color
	OK          ui.Color
	Warn        ui.Color
	Critical    ui.Color
	Offline     ui.Color
	Track       ui.Color
}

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

// card builds a clean Apple-native inset grouped card: crisp surface lifted
// gently off the grouped background via soft ambient shadow, never loud borders.
func card(c *ui.Context, p palette) ui.Element {
	el := ui.Column(c).Padding(cardPadY, cardPadX).Gap(9).Radius(cardRadius).
		Background(p.Card).
		Shadow(0, 2, 10, 0, p.Shadow)
	if p.CardBorder != ui.Transparent {
		el.Border(1, p.CardBorder)
	}
	return el
}

// label renders a quiet iOS/macOS grouped section header placed above a card.
func label(c *ui.Context, p palette, text string) ui.Element {
	return ui.Text(c, text).FontSize(12).FontWeight(600).
		TextColor(p.TextMuted).Padding(2, 4, 0, 4).NoWrap()
}

// hline draws an ultra-subtle inset hairline separator between rows inside a card.
func hline(c *ui.Context, p palette) ui.Element {
	return ui.Box(c).Height(1).MarginY(1).Background(p.Hairline)
}
