package ui

import (
	"strings"

	"charm.land/bubbles/v2/help"
	"charm.land/bubbles/v2/key"
	"charm.land/lipgloss/v2"
)

// HelpOverlay renders context-specific key bindings as a floating panel.
type HelpOverlay struct {
	model help.Model
	keys  help.KeyMap
	title string
}

// NewHelpOverlay returns an overlay showing the given key map with matching title.
func NewHelpOverlay(title string, keys help.KeyMap) HelpOverlay {
	return HelpOverlay{model: NewHelpModel(), keys: keys, title: title}
}

// View renders the overlay box at most maxW cells wide: key columns that do not
// fit beside each other move to further rows, so no key is cut off.
func (o HelpOverlay) View(maxW int) string {
	const chrome = 6 // border and horizontal padding
	body := o.body(maxW - chrome)

	titleStr := lipgloss.NewStyle().
		Foreground(ColorAccent).
		Background(ColorBg).
		Bold(true).
		Render(o.title)

	dismiss := lipgloss.NewStyle().
		Foreground(ColorFgFaint).
		Background(ColorBg).
		Render("? / esc  close")

	// Measure the widest visible line across all content sections.
	contentW := 0
	for _, line := range strings.Split(body, "\n") {
		if w := lipgloss.Width(line); w > contentW {
			contentW = w
		}
	}
	if w := lipgloss.Width(titleStr); w > contentW {
		contentW = w
	}
	if w := lipgloss.Width(dismiss); w > contentW {
		contentW = w
	}

	// Manually pad every line of the inner block to contentW so that lipgloss
	// does not need to apply its own Width (which would word-wrap the ANSI text).
	inner := titleStr + "\n\n" + body + "\n\n" + dismiss
	var paddedLines []string
	bg := lipgloss.NewStyle().Background(ColorBg)
	for line := range strings.SplitSeq(inner, "\n") {
		if pad := contentW - lipgloss.Width(line); pad > 0 {
			line += bg.Render(strings.Repeat(" ", pad))
		}
		paddedLines = append(paddedLines, line)
	}

	box := lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(ColorBorderHi).
		Background(ColorBg).
		Padding(1, 2)

	// Render without Width so lipgloss never word-wraps the pre-formatted text.
	return box.Render(strings.Join(paddedLines, "\n"))
}

// body lays the key columns out in as many rows as width needs.
func (o HelpOverlay) body(width int) string {
	var rows []string
	var row [][]key.Binding
	for _, column := range o.keys.FullHelp() {
		if len(row) > 0 && lipgloss.Width(o.model.FullHelpView(append(row, column))) > width {
			rows = append(rows, o.model.FullHelpView(row))
			row = nil
		}
		row = append(row, column)
	}
	rows = append(rows, o.model.FullHelpView(row))
	return strings.Join(rows, "\n\n")
}
