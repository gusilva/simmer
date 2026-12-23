package ui

import (
	"path"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"simmer/internal/device"
)

// ConfirmReplaceFileMsg is the user's consent to overwrite the device file.
type ConfirmReplaceFileMsg struct{}

// ── ReplaceFileAlert ──────────────────────────────────────────────────────────

const replaceAlertW = 56

// ReplaceFileAlert is a confirmation dialog before an upload overwrites a file.
type ReplaceFileAlert struct {
	dev          device.Device
	path         string // the existing file on the device
	confirmFocus bool   // false = Cancel focused, true = Replace focused
}

// NewReplaceFileAlert returns an alert with Cancel focused by default.
func NewReplaceFileAlert(dev device.Device, path string) ReplaceFileAlert {
	return ReplaceFileAlert{dev: dev, path: path}
}

// Update handles key events. It has no single-letter shortcut for Replace: the
// alert appears when a transfer reports the conflict, possibly mid-typing.
func (m ReplaceFileAlert) Update(msg tea.Msg) (ReplaceFileAlert, tea.Cmd) {
	k, ok := msg.(tea.KeyPressMsg)
	if !ok {
		return m, nil
	}
	switch k.String() {
	case "esc", "n", "N":
		return m, func() tea.Msg { return CancelOverlayMsg{} }
	case "enter":
		if m.confirmFocus {
			return m, func() tea.Msg { return ConfirmReplaceFileMsg{} }
		}
		return m, func() tea.Msg { return CancelOverlayMsg{} }
	case "tab", "left", "h", "right", "l":
		m.confirmFocus = !m.confirmFocus
	}
	return m, nil
}

// View renders the alert box as an ANSI string for overlay placement.
func (m ReplaceFileAlert) View() string {
	innerW := replaceAlertW - 6

	norm := lipgloss.NewStyle().Foreground(ColorFg).Background(ColorBg)
	faint := lipgloss.NewStyle().Foreground(ColorFgDim).Background(ColorBg)
	hintKey := lipgloss.NewStyle().Foreground(ColorBorderHi).Background(ColorBg).Bold(true)
	hintVerb := lipgloss.NewStyle().Foreground(ColorFgFaint).Background(ColorBg)

	cancelStyle := lipgloss.NewStyle().
		Foreground(ColorFgDim).Background(ColorBg).
		Border(lipgloss.RoundedBorder()).BorderForeground(ColorBorder).
		Padding(0, 2)
	cancelFocusStyle := lipgloss.NewStyle().
		Foreground(ColorBg).Background(ColorFgDim).Bold(true).
		Border(lipgloss.RoundedBorder()).BorderForeground(ColorFgDim).
		Padding(0, 2)
	replaceStyle := lipgloss.NewStyle().
		Foreground(ColorWarn).Background(ColorBg).
		Border(lipgloss.RoundedBorder()).BorderForeground(ColorBorder).
		Padding(0, 2)
	replaceFocusStyle := lipgloss.NewStyle().
		Foreground(ColorBg).Background(ColorWarn).Bold(true).
		Border(lipgloss.RoundedBorder()).BorderForeground(ColorWarn).
		Padding(0, 2)

	box := lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(ColorWarn).
		Background(ColorBg).
		Padding(1, 2)

	var b strings.Builder
	b.WriteString(lipgloss.NewStyle().Foreground(ColorWarn).Background(ColorBg).Bold(true).Render("Replace File"))
	b.WriteString("\n\n")
	b.WriteString(norm.Render(truncateName(path.Base(m.path), innerW) + " already exists"))
	b.WriteString("\n")
	b.WriteString(faint.Render(truncateName(m.dev.Name+": "+path.Dir(m.path), innerW)))
	b.WriteString("\n\n")

	cancelBtn := cancelStyle.Render("Cancel")
	replaceBtn := replaceStyle.Render("Replace")
	if !m.confirmFocus {
		cancelBtn = cancelFocusStyle.Render("Cancel")
	} else {
		replaceBtn = replaceFocusStyle.Render("Replace")
	}

	buttons := lipgloss.JoinHorizontal(lipgloss.Top, cancelBtn, "   ", replaceBtn)
	b.WriteString(lipgloss.NewStyle().Width(innerW).Align(lipgloss.Center).Background(ColorBg).Render(buttons))
	b.WriteString("\n\n")

	sep := hintVerb.Render("  ")
	hints := strings.Join([]string{
		hintKey.Render("Tab") + hintVerb.Render(" switch"),
		hintKey.Render("Enter") + hintVerb.Render(" choose"),
		hintKey.Render("Esc") + hintVerb.Render(" cancel"),
	}, sep)
	b.WriteString(hints)

	return box.Width(replaceAlertW).Render(b.String())
}
