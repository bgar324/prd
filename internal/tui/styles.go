package tui

import (
	"github.com/charmbracelet/lipgloss"

	"github.com/bgar324/prd/internal/model"
)

// Palette — calm, low-noise, GitHub-adjacent. Reads well on dark terminals; the
// colors are also distinct enough for most light themes.
const (
	cGreen  = "3FB950"
	cRed    = "F85149"
	cYellow = "D29922"
	cBlue   = "58A6FF"
	cPurple = "BC8CFF"
	cMuted  = "8B949E"
	cDim    = "6E7681"
	cText   = "C9D1D9"
	cBorder = "30363D"
)

var (
	titleStyle = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color(cText))
	repoStyle  = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color(cBlue))
	metaStyle  = lipgloss.NewStyle().Foreground(lipgloss.Color(cDim))
	sectStyle  = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color(cPurple))

	selGlyph = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color(cAccentColor()))
	numStyle = lipgloss.NewStyle().Foreground(lipgloss.Color(cMuted))
	draftTtl = lipgloss.NewStyle().Foreground(lipgloss.Color(cDim))

	keyStyle  = lipgloss.NewStyle().Foreground(lipgloss.Color(cBlue))
	hintDim   = lipgloss.NewStyle().Foreground(lipgloss.Color(cBorder))
	footStyle = lipgloss.NewStyle().Foreground(lipgloss.Color(cMuted))
	errStyle  = lipgloss.NewStyle().Foreground(lipgloss.Color(cRed))
	okStyle   = lipgloss.NewStyle().Foreground(lipgloss.Color(cGreen))
	warnStyle = lipgloss.NewStyle().Foreground(lipgloss.Color(cYellow))

	modalBox = lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(lipgloss.Color(cBorder)).
			Padding(1, 2)
)

func cAccentColor() string { return cBlue }

// badgeColor maps a derived badge to its display color.
func badgeColor(b model.Badge) string {
	switch b {
	case model.BadgeGreen:
		return cGreen
	case model.BadgeCIFail, model.BadgeConflict, model.BadgeChanges:
		return cRed
	case model.BadgeRunning, model.BadgePending:
		return cYellow
	case model.BadgeReview:
		return cYellow
	case model.BadgeBlocked:
		return cYellow
	case model.BadgeDraft:
		return cDim
	default:
		return cMuted
	}
}

// ciColor maps a CI state to a color.
func ciColor(s model.CIState) string {
	switch s {
	case model.CIPassing:
		return cGreen
	case model.CIFailing:
		return cRed
	case model.CIRunning, model.CIPending:
		return cYellow
	default:
		return cDim
	}
}

func glyphColor(glyph string) string {
	switch glyph {
	case "✓":
		return cGreen
	case "✕":
		return cRed
	case "◷":
		return cYellow
	default:
		return cDim
	}
}
