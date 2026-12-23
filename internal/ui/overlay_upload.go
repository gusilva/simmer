package ui

import (
	"os"
	"strings"

	"charm.land/bubbles/v2/filepicker"
	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"simmer/internal/device"
)

// UploadSourceMsg reports the file on the Mac chosen for upload.
type UploadSourceMsg struct {
	Device device.Device
	Dir    string // destination folder on the device
	Local  string
}

// ── UploadPickerModal ─────────────────────────────────────────────────────────

// UploadPickerModal browses the Mac for the one file to upload.
type UploadPickerModal struct {
	dev device.Device
	dir string
	fp  filepicker.Model
}

// NewUploadPickerModal opens the picker in startDir. The returned Cmd reads
// the directory and must be run by the caller.
func NewUploadPickerModal(dev device.Device, dir, startDir string) (UploadPickerModal, tea.Cmd) {
	m := UploadPickerModal{dev: dev, dir: dir, fp: newUploadPicker(startDir, false)}
	return m, m.fp.Init()
}

func newUploadPicker(current string, hidden bool) filepicker.Model {
	fp := filepicker.New()
	fp.CurrentDirectory = current
	fp.ShowHidden = hidden
	fp.ShowPermissions = false
	fp.AutoHeight = false
	fp.SetHeight(installPickerH)

	// esc cancels the whole modal, so it cannot also mean "back".
	fp.KeyMap.Back = key.NewBinding(key.WithKeys("h", "backspace", "left"))
	// Choosing a file is handled by the modal; the picker only navigates.
	fp.FileAllowed = false

	s := filepicker.DefaultStyles()
	s.Cursor = lipgloss.NewStyle().Foreground(ColorAccent)
	s.Selected = lipgloss.NewStyle().Foreground(ColorAccent).Bold(true)
	s.Directory = lipgloss.NewStyle().Foreground(ColorBorderHi)
	s.File = lipgloss.NewStyle().Foreground(ColorFg)
	// Every file is uploadable, though the picker considers none selectable.
	s.DisabledFile = s.File
	s.DisabledSelected = s.Selected
	s.DisabledCursor = s.Cursor
	s.FileSize = s.FileSize.Foreground(ColorFgFaint)
	s.EmptyDirectory = lipgloss.NewStyle().Foreground(ColorFgFaint).
		PaddingLeft(2).SetString("(empty directory)")
	fp.Styles = s
	return fp
}

// Update handles all messages for the modal, including the picker's own
// directory reads.
func (m UploadPickerModal) Update(msg tea.Msg) (UploadPickerModal, tea.Cmd) {
	if k, ok := msg.(tea.KeyPressMsg); ok {
		switch k.String() {
		case "esc":
			return m, func() tea.Msg { return CancelOverlayMsg{} }
		case ".":
			// A fresh picker, because the old cursor position may not exist
			// in the new listing.
			m.fp = newUploadPicker(m.fp.CurrentDirectory, !m.fp.ShowHidden)
			return m, m.fp.Init()
		case "enter", "space":
			path := m.fp.HighlightedPath()
			info, err := os.Stat(path) // follows symlinks
			if err == nil && info.Mode().IsRegular() {
				chosen := UploadSourceMsg{Device: m.dev, Dir: m.dir, Local: path}
				return m, func() tea.Msg { return chosen }
			}
			if k.String() == "space" {
				return m, nil
			}
		}
	}
	var cmd tea.Cmd
	m.fp, cmd = m.fp.Update(msg)
	return m, cmd
}

// View renders the modal for overlay placement.
func (m UploadPickerModal) View() string {
	innerW := installModalW - 6

	hintKey := lipgloss.NewStyle().Foreground(ColorBorderHi).Background(ColorBg).Bold(true)
	hintVerb := lipgloss.NewStyle().Foreground(ColorFgFaint).Background(ColorBg)
	dim := lipgloss.NewStyle().Foreground(ColorFgDim).Background(ColorBg)

	var b strings.Builder
	b.WriteString(lipgloss.NewStyle().Foreground(ColorAccent).Background(ColorBg).Bold(true).
		Render("Upload File"))
	b.WriteString("\n")
	b.WriteString(hintVerb.Render(truncateName("to "+m.dev.Name+": "+m.dir, innerW)))
	b.WriteString("\n\n")
	b.WriteString(dim.Render(truncateName(m.fp.CurrentDirectory, innerW)))
	b.WriteString("\n")
	// Long names must not wrap, which would break the box.
	b.WriteString(lipgloss.NewStyle().MaxWidth(innerW).Render(strings.TrimRight(m.fp.View(), "\n")))
	b.WriteString("\n\n")

	hidden := " show hidden"
	if m.fp.ShowHidden {
		hidden = " hide hidden"
	}
	b.WriteString(strings.Join([]string{
		hintKey.Render("Enter") + hintVerb.Render(" upload/open"),
		hintKey.Render("h/←") + hintVerb.Render(" back"),
		hintKey.Render(".") + hintVerb.Render(hidden),
		hintKey.Render("Esc") + hintVerb.Render(" cancel"),
	}, hintVerb.Render("  ")))

	return lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(ColorBorderHi).
		Background(ColorBg).
		Padding(1, 2).
		Width(installModalW).
		Render(b.String())
}
