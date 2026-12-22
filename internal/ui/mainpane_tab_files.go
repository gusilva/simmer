package ui

import (
	"fmt"
	"strings"

	"simmer/internal/device"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

func (m MainPane) renderFiles(innerW, innerH int) string {
	if m.tree == nil {
		lines := m.renderTreePane(innerW, innerH)
		return strings.Join(lines, "\n")
	}

	treeW, _, previewW := filesLayout(innerW)

	treeLines := m.renderTreePane(treeW, innerH)
	previewLines := m.renderPreviewPane(previewW, innerH)

	sep := lipgloss.NewStyle().
		Foreground(ColorBorder).
		Background(ColorBg).
		Render("│")

	rows := make([]string, 0, innerH)
	for i := range innerH {
		t := padBg(treeW)
		p := padBg(previewW)
		if i < len(treeLines) {
			t = treeLines[i]
		}
		if i < len(previewLines) {
			p = previewLines[i]
		}
		rows = append(rows, t+sep+p)
	}
	return strings.Join(rows, "\n")
}

// ── Files: tree pane ───────────────────────────────────────────────────

// isDatabaseFile reports whether name looks like a SQLite database, by
// extension.
type treeRow struct {
	node  *device.FileNode
	depth int
}

// ActivateTreeRow performs the effect of "enter" on the currently
// highlighted tree row: toggling a directory's expanded state, or opening
// the SQLite viewer for a recognized database file. Shared by the "enter"
// key and the double-click action menu.
func (m *MainPane) ActivateTreeRow() tea.Cmd {
	rows := m.visibleTreeRows()
	if m.treeIdx < 0 || m.treeIdx >= len(rows) {
		return nil
	}
	n := rows[m.treeIdx].node
	if !n.IsDir {
		if m.active == nil {
			return nil
		}
		if !device.IsDatabaseFile(n.Name) {
			return nil
		}
		dev := *m.active
		packageID := ""
		if m.selectedApp != nil {
			packageID = m.selectedApp.BundleID
		}
		nodeName := n.Name
		nodePath := n.Path
		return func() tea.Msg {
			return ShowSQLiteViewerMsg{
				Device:    dev,
				PackageID: packageID,
				DBPath:    nodePath,
				DBName:    nodeName,
			}
		}
	}

	m.expanded[n.Path] = !m.expanded[n.Path]

	// A directory that has never been listed is listed now: the first
	// listing is depth-capped, so everything below it arrives this way.
	var cmd tea.Cmd
	if m.expanded[n.Path] && m.needsListing(n) {
		m.loadingPaths[n.Path] = true
		path := n.Path
		cmd = func() tea.Msg { return RequestSubtreeMsg{Path: path} }
	}

	rows = m.visibleTreeRows()
	if m.treeIdx >= len(rows) {
		m.treeIdx = len(rows) - 1
	}
	if m.treeIdx < 0 {
		m.treeIdx = 0
	}

	return cmd
}

// needsListing reports whether a directory's entries still have to be
// fetched: it has none, nobody is fetching them, and it has never been
// listed (an empty directory must not be asked for twice).
func (m MainPane) needsListing(n *device.FileNode) bool {
	return n.IsDir &&
		len(n.Children) == 0 &&
		!m.loadingPaths[n.Path] &&
		!m.loadedPaths[n.Path]
}

func (m MainPane) flattenTree() []treeRow {
	var out []treeRow
	if m.tree == nil {
		return out
	}
	var walk func(n *device.FileNode, depth int)
	walk = func(n *device.FileNode, depth int) {
		out = append(out, treeRow{node: n, depth: depth})
		if !n.IsDir || !m.expanded[n.Path] {
			return
		}
		for i := range n.Children {
			walk(&n.Children[i], depth+1)
		}
	}
	for i := range m.tree.Children {
		walk(&m.tree.Children[i], 0)
	}
	return out
}

func (m MainPane) renderTreePane(w, h int) []string {
	if m.fileSearch.active {
		return m.renderSearchPane(w, h)
	}

	// The path now rides on the "[3] Files" label row (renderPanelLabel); keep
	// one blank line so the tree doesn't butt against the header.
	lines := []string{padBg(w)}

	if m.tree == nil && m.active != nil {
		hint := "  loading files…"
		rendered := lipgloss.NewStyle().Foreground(ColorFgFaint).Background(ColorBg).Render(hint)
		pad := w - lipgloss.Width(rendered)
		if pad > 0 {
			rendered += lipgloss.NewStyle().Background(ColorBg).Render(strings.Repeat(" ", pad))
		}
		lines = append(lines, rendered)
		for len(lines) < h {
			lines = append(lines, padBg(w))
		}
		return lines
	}

	visibleH := max(h-len(lines), 1)
	rows := m.visibleTreeRows()

	// Window the slice so the cursor is always visible.
	offset := 0
	if m.treeIdx >= visibleH {
		offset = m.treeIdx - visibleH + 1
	}
	end := min(offset+visibleH, len(rows))

	for i := offset; i < end; i++ {
		lines = append(lines, m.renderTreeRow(rows[i], w, i == m.treeIdx))
	}
	for len(lines) < h {
		lines = append(lines, padBg(w))
	}
	return lines
}

func (m MainPane) renderTreeRow(r treeRow, w int, selected bool) string {
	bg := lipgloss.NewStyle().Background(ColorBg)

	indent := strings.Repeat("  ", r.depth)

	caretCh := " "
	if r.node.IsDir {
		if m.expanded[r.node.Path] {
			caretCh = "▾"
		} else {
			caretCh = "▸"
		}
	}

	meta := ""
	switch {
	case !r.node.IsDir:
		meta = formatSize(r.node.Size)
	case m.loadingPaths[r.node.Path]:
		meta = "…"
	case len(r.node.Children) > 0:
		meta = ""
	case m.loadedPaths[r.node.Path]:
		meta = "—" // listed, genuinely empty
	default:
		meta = "·" // not listed yet; expanding fetches it
	}

	// Layout: " " + indent + caret(1) + " " + name + GAP + meta + " "
	prefixW := 1 + lipgloss.Width(indent) + 1 + 1
	metaW := lipgloss.Width(meta)
	const minGap = 1
	const trailW = 1
	nameMax := max(w-prefixW-metaW-trailW-minGap, 1)
	nameStr := truncateName(r.node.Name, nameMax)
	nameW := lipgloss.Width(nameStr)
	gap := max(w-prefixW-nameW-metaW-trailW, minGap)

	if selected {
		sel := lipgloss.NewStyle().Foreground(ColorBg).Background(ColorAccent).Bold(true)
		return sel.Render(" " + indent + caretCh + " " + nameStr +
			strings.Repeat(" ", gap) + meta + " ")
	}

	nameC := ColorFg
	if r.node.IsDir {
		nameC = ColorInfo
	}
	caret := lipgloss.NewStyle().Foreground(ColorFgFaint).Background(ColorBg).Render(caretCh)
	name := lipgloss.NewStyle().Foreground(nameC).Background(ColorBg).Render(nameStr)
	metaStyled := lipgloss.NewStyle().Foreground(ColorFgFaint).Background(ColorBg).Render(meta)

	left := " " + indent + caret + " " + name
	return left + bg.Render(strings.Repeat(" ", gap)) + metaStyled + bg.Render(" ")
}

// ── Files: preview pane ────────────────────────────────────────────────

func (m MainPane) renderPreviewPane(w, h int) []string {
	if m.fileSearch.active {
		return m.renderSearchPreview(w, h)
	}

	rows := m.visibleTreeRows()
	var sel *device.FileNode
	if m.treeIdx >= 0 && m.treeIdx < len(rows) {
		sel = rows[m.treeIdx].node
	}

	// Leading blank so the "preview …" line sits level with the first tree row
	// (the tree pane also opens with one blank line).
	lines := []string{padBg(w)}

	if sel == nil {
		lines = append(lines, " "+lipgloss.NewStyle().
			Foreground(ColorFgFaint).
			Background(ColorBg).
			Render("preview"))
	} else {
		const labelText = "preview "
		nameBudget := w - 1 - len(labelText)
		nameStr := truncateName(sel.Name, nameBudget)
		labelL := lipgloss.NewStyle().Foreground(ColorFgFaint).Background(ColorBg).Render(labelText)
		labelN := lipgloss.NewStyle().Foreground(ColorFg).Background(ColorBg).Render(nameStr)
		lines = append(lines, " "+labelL+labelN)
	}
	lines = append(lines, padBg(w))

	if sel != nil {
		for _, f := range previewFields(sel) {
			lines = append(lines, renderField(f.k, f.v, w))
		}
		lines = append(lines, padBg(w))
		lines = append(lines, " "+lipgloss.NewStyle().
			Foreground(ColorFgFaint).
			Background(ColorBg).
			Render("── content ──"))
		for _, body := range previewContent(sel) {
			lines = append(lines, " "+lipgloss.NewStyle().
				Foreground(ColorFgDim).
				Background(ColorBg).
				Render(body))
		}
		if m.UploadFileCmd() != nil {
			lines = append(lines, " "+lipgloss.NewStyle().Foreground(ColorAccent).Background(ColorBg).Render("u → Upload file…"))
		}
		// SQLite viewer hint
		if !sel.IsDir && m.active != nil {
			if device.IsDatabaseFile(sel.Name) {
				lines = append(lines, padBg(w))
				lines = append(lines, " "+lipgloss.NewStyle().
					Foreground(ColorAccent).
					Background(ColorBg).
					Render("Enter → SQLite viewer"))
			}
		}
	}

	return fitColumn(lines, w, h)
}

// fitColumn makes lines exactly w cells wide and h rows tall: long lines are
// clipped with an ellipsis, short ones padded, missing rows filled. A column
// drawn beside another must never exceed its width — the terminal wraps the
// excess onto the next row and shifts everything below it.
func fitColumn(lines []string, w, h int) []string {
	bg := lipgloss.NewStyle().Background(ColorBg)
	if len(lines) > h {
		lines = lines[:h]
	}
	for i, line := range lines {
		if lipgloss.Width(line) > w {
			line = ansi.Truncate(line, w, "…")
		}
		if pad := w - lipgloss.Width(line); pad > 0 {
			line += bg.Render(strings.Repeat(" ", pad))
		}
		lines[i] = line
	}
	for len(lines) < h {
		lines = append(lines, padBg(w))
	}
	return lines
}

type kv struct{ k, v string }

func previewFields(n *device.FileNode) []kv {
	if n.IsDir {
		return []kv{
			{"type", "directory"},
			{"items", fmt.Sprintf("%d", len(n.Children))},
			{"modified", n.Modified.Format("2006-01-02 15:04:05")},
			{"permissions", n.Permissions},
		}
	}
	return []kv{
		{"type", "file " + fileExtSuffix(n.Name)},
		{"size", formatSize(n.Size)},
		{"modified", n.Modified.Format("2006-01-02 15:04:05")},
		{"permissions", n.Permissions},
	}
}

func previewContent(n *device.FileNode) []string {
	if n.IsDir {
		return []string{fmt.Sprintf("(directory — %d entries)", len(n.Children))}
	}
	if device.IsDatabaseFile(n.Name) {
		return []string{
			"SQLite database",
			formatSize(n.Size),
		}
	}
	if strings.HasSuffix(n.Name, ".log") || strings.HasSuffix(n.Name, ".json") {
		return []string{fmt.Sprintf("(text — %s)", formatSize(n.Size))}
	}
	return []string{fmt.Sprintf("(binary — %s)", formatSize(n.Size))}
}

func renderField(k, v string, w int) string {
	const keyW = 12
	const trailW = 1
	keyText := k
	if len(keyText) > keyW {
		keyText = keyText[:keyW]
	}
	keyText = padRight(keyText, keyW)

	valBudget := max(w-1-keyW-1-trailW, 1)
	if lipgloss.Width(v) > valBudget {
		v = truncateName(v, valBudget)
	}

	keyStyled := lipgloss.NewStyle().Foreground(ColorFgFaint).Background(ColorBg).Render(keyText)
	valStyled := lipgloss.NewStyle().Foreground(ColorFg).Background(ColorBg).Render(v)

	row := " " + keyStyled + " " + valStyled
	if pad := w - lipgloss.Width(row); pad > 0 {
		row += lipgloss.NewStyle().Background(ColorBg).Render(strings.Repeat(" ", pad))
	}
	return row
}

func padRight(s string, n int) string {
	w := lipgloss.Width(s)
	if w >= n {
		return s
	}
	return s + strings.Repeat(" ", n-w)
}

func fileExtSuffix(name string) string {
	if i := strings.LastIndex(name, "."); i >= 0 {
		return "(" + name[i:] + ")"
	}
	return ""
}

func formatSize(b int64) string {
	switch {
	case b >= 1_000_000_000:
		return fmt.Sprintf("%.1f GB", float64(b)/1_000_000_000)
	case b >= 1_000_000:
		return fmt.Sprintf("%.1f MB", float64(b)/1_000_000)
	case b >= 1_000:
		return fmt.Sprintf("%d KB", b/1_000)
	default:
		return fmt.Sprintf("%d B", b)
	}
}

// ChooseUploadMsg asks the parent to let the user pick the destination folder.
// Dir is only the suggestion: the highlighted shared-storage folder, or
// DefaultUploadDir when something else is highlighted.
type ChooseUploadMsg struct {
	Device device.Device
	Dir    string
}

// DefaultUploadDir is suggested when the highlighted row is not a folder the
// user could upload into.
const DefaultUploadDir = "/sdcard/Download"

// UploadFileCmd is shared by the folder menu and keyboard shortcut. It is
// offered for any running Android device; the user confirms the folder.
func (m MainPane) UploadFileCmd() tea.Cmd {
	if !m.IsFilesPanel() || m.active == nil || m.fileSearch.active || m.filesFiltering ||
		!device.CanUploadTo(*m.active, DefaultUploadDir) {
		return nil
	}
	dir := DefaultUploadDir
	if n := m.SelectedTreeNode(); n != nil && n.IsDir && device.CanUploadTo(*m.active, n.Path) {
		dir = n.Path
	}
	msg := ChooseUploadMsg{Device: *m.active, Dir: dir}
	return func() tea.Msg { return msg }
}
