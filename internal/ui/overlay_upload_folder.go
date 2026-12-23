package ui

import (
	"path"
	"strings"

	"simmer/internal/device"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
)

// RequestUploadFolderMsg asks the parent to list a device folder for the
// folder picker, which answers through SetListing.
type RequestUploadFolderMsg struct {
	Device device.Device
	Dir    string
}

// UploadFolderMsg reports the destination folder chosen for upload.
type UploadFolderMsg struct {
	Device device.Device
	Dir    string
}

// ── UploadFolderModal ─────────────────────────────────────────────────────────

// UploadFolderModal browses the device's shared storage for the folder to
// upload into. Its first row is the folder being browsed; the rest are that
// folder's subfolders.
type UploadFolderModal struct {
	dev     device.Device
	dir     string
	folders []string // every subfolder, hidden ones included
	hidden  bool
	cursor  int // 0 = dir itself
	offset  int
	loading bool
	errMsg  string
}

// NewUploadFolderModal starts browsing at dir. The returned Cmd requests its
// listing and must be run by the caller.
func NewUploadFolderModal(dev device.Device, dir string) (UploadFolderModal, tea.Cmd) {
	m := UploadFolderModal{dev: dev}
	cmd := m.open(dir)
	return m, cmd
}

func (m *UploadFolderModal) open(dir string) tea.Cmd {
	m.dir, m.folders, m.cursor, m.offset, m.loading, m.errMsg = dir, nil, 0, 0, true, ""
	msg := RequestUploadFolderMsg{Device: m.dev, Dir: dir}
	return func() tea.Msg { return msg }
}

// SetListing delivers a requested listing. One for a folder the user has
// since left is ignored.
func (m *UploadFolderModal) SetListing(dir string, entries []device.FileNode, err error) {
	if dir != m.dir {
		return
	}
	m.loading, m.folders, m.errMsg = false, nil, ""
	if err != nil {
		m.errMsg = err.Error()
		return
	}
	for _, e := range entries {
		// Folders uploads are refused in, such as Android/data, are left out.
		if e.IsDir && device.CanUploadTo(m.dev, path.Join(dir, e.Name)) {
			m.folders = append(m.folders, e.Name)
		}
	}
}

func (m UploadFolderModal) visible() []string {
	if m.hidden {
		return m.folders
	}
	var out []string
	for _, name := range m.folders {
		if !strings.HasPrefix(name, ".") {
			out = append(out, name)
		}
	}
	return out
}

// highlighted is the folder under the cursor.
func (m UploadFolderModal) highlighted() string {
	folders := m.visible()
	if m.cursor < 1 || m.cursor > len(folders) {
		return m.dir
	}
	return path.Join(m.dir, folders[m.cursor-1])
}

// choose picks dir as the destination, unless it could not be listed.
func (m UploadFolderModal) choose(dir string) tea.Cmd {
	if dir == m.dir && (m.loading || m.errMsg != "") {
		return nil
	}
	msg := UploadFolderMsg{Device: m.dev, Dir: dir}
	return func() tea.Msg { return msg }
}

// Update handles key events.
func (m UploadFolderModal) Update(msg tea.Msg) (UploadFolderModal, tea.Cmd) {
	k, ok := msg.(tea.KeyPressMsg)
	if !ok {
		return m, nil
	}
	var cmd tea.Cmd
	switch k.String() {
	case "esc":
		return m, func() tea.Msg { return CancelOverlayMsg{} }
	case "up", "k":
		m.cursor = max(m.cursor-1, 0)
	case "down", "j":
		m.cursor = min(m.cursor+1, len(m.visible()))
	case "enter":
		if m.cursor == 0 {
			return m, m.choose(m.dir)
		}
		cmd = m.open(m.highlighted())
	case "l", "right":
		if m.cursor > 0 {
			cmd = m.open(m.highlighted())
		}
	case "space":
		return m, m.choose(m.highlighted())
	case "h", "left", "backspace":
		// Stops at the top of shared storage.
		if parent := path.Dir(m.dir); device.CanUploadTo(m.dev, parent) {
			cmd = m.open(parent)
		}
	case ".":
		m.hidden = !m.hidden
		m.cursor, m.offset = 0, 0
	}
	m.offset = min(m.offset, m.cursor)
	m.offset = max(m.offset, m.cursor-installPickerH+1)
	return m, cmd
}

// View renders the modal for overlay placement.
func (m UploadFolderModal) View() string {
	innerW := installModalW - 6

	hintKey := lipgloss.NewStyle().Foreground(ColorBorderHi).Background(ColorBg).Bold(true)
	hintVerb := lipgloss.NewStyle().Foreground(ColorFgFaint).Background(ColorBg)
	dim := lipgloss.NewStyle().Foreground(ColorFgDim).Background(ColorBg)
	folder := lipgloss.NewStyle().Foreground(ColorBorderHi).Background(ColorBg)
	selected := lipgloss.NewStyle().Foreground(ColorAccent).Background(ColorBg).Bold(true)

	rows := []string{"Upload here"}
	for _, name := range m.visible() {
		rows = append(rows, name+"/")
	}
	lines := make([]string, 0, installPickerH)
	for i := m.offset; i < min(m.offset+installPickerH, len(rows)); i++ {
		name := truncateName(rows[i], innerW-2)
		style, prefix := folder, "  "
		if i == 0 {
			style = dim
		}
		if i == m.cursor {
			style, prefix = selected, "> "
		}
		lines = append(lines, style.Render(prefix+name))
	}
	switch {
	case m.loading:
		lines = append(lines, hintVerb.Render("  loading…"))
	case m.errMsg != "":
		lines = append(lines, lipgloss.NewStyle().Foreground(ColorErr).Background(ColorBg).
			Render("  "+truncateName(m.errMsg, innerW-2)))
	}
	for len(lines) < installPickerH {
		lines = append(lines, "")
	}

	hidden := " show hidden"
	if m.hidden {
		hidden = " hide hidden"
	}
	hint := func(key, verb string) string { return hintKey.Render(key) + hintVerb.Render(verb) }
	sep := hintVerb.Render("  ")

	return lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(ColorBorderHi).
		Background(ColorBg).
		Padding(1, 2).
		Width(installModalW).
		Render(strings.Join([]string{
			lipgloss.NewStyle().Foreground(ColorAccent).Background(ColorBg).Bold(true).Render("Upload To"),
			hintVerb.Render(truncateName("on "+m.dev.Name, innerW)),
			"",
			dim.Render(truncateName(m.dir, innerW)),
			strings.Join(lines, "\n"),
			"",
			hint("Enter", " open/choose") + sep + hint("Space", " choose") + sep + hint("h/←", " back"),
			hint(".", hidden) + sep + hint("Esc", " cancel"),
		}, "\n"))
}
