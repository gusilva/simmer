package app

import (
	"simmer/internal/ui"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
)

func (m model) topBarParams() ui.TopBarParams {
	return ui.TopBarParams{
		Width:        m.width,
		AppVersion:   m.appVersion,
		BootedCount:  m.bootedCount,
		IOSCount:     m.iosCount,
		AndroidCount: m.androidCount,
		ToolVersions: m.toolVersions,
		AdbServer:    m.adbServer,
		Instance:     m.instanceState(),
	}
}

// The smallest terminal the layout is built for. Below it panels wrap and
// overflow, and the DB viewer cannot lay out its panes at all, so the whole
// TUI is replaced by a resize prompt (see RenderTooSmall).
const (
	minTermWidth  = 80
	minTermHeight = 24
)

// tooSmall reports whether the terminal is below the minimum size. Before
// the first size report the size is unknown, not small.
func (m model) tooSmall() bool {
	return m.width > 0 && (m.width < minTermWidth || m.height < minTermHeight)
}

func (m model) View() tea.View {
	if m.tooSmall() {
		// Nothing clickable is on screen; stale hit areas must not fire.
		*m.layout = appLayout{}
		return m.newView(ui.RenderTooSmall(m.width, m.height, minTermWidth, minTermHeight))
	}

	topBar := ui.RenderTopBar(m.topBarParams())

	footerHelp := ui.NewHelpModel()
	footerHelp.SetWidth(m.width - 4)
	footerStatus := m.status
	if m.installing || m.booting {
		spinView := m.installSpinner.View()
		if footerStatus != "" {
			footerStatus = spinView + " " + footerStatus
		} else {
			footerStatus = spinView
		}
	}
	footer := ui.RenderFooter(ui.FooterParams{
		Width:  m.width,
		Status: footerStatus,
		Kind:   m.statusKind,
		Help:   footerHelp,
	})

	bodyTop := lipgloss.Height(topBar)
	bodyH := max(m.height-bodyTop-lipgloss.Height(footer), 0)

	var body string
	if m.loading && m.sidebar.SelectedDevice() == nil {
		body = "\n  " + lipgloss.NewStyle().
			Foreground(ui.ColorFgFaint).
			Background(ui.ColorBg).
			Render("fetching devices…")
		*m.layout = appLayout{}
	} else {
		sidebar := lipgloss.NewStyle().
			Padding(1, 1, 0, 1).
			Background(ui.ColorBg).
			Render(m.sidebar.View())
		mainPane := lipgloss.NewStyle().
			Padding(1, 1, 0, 0).
			Background(ui.ColorBg).
			Render(m.mainPane.View())
		body = lipgloss.JoinHorizontal(lipgloss.Top, sidebar, mainPane)

		*m.layout = appLayout{
			sidebar:  rect{x: 0, y: bodyTop, w: lipgloss.Width(sidebar), h: lipgloss.Height(sidebar)},
			mainPane: rect{x: lipgloss.Width(sidebar), y: bodyTop, w: lipgloss.Width(mainPane), h: lipgloss.Height(mainPane)},
		}
	}

	body = lipgloss.NewStyle().
		Width(m.width).
		Height(bodyH).
		Background(ui.ColorBg).
		Render(body)

	baseStr := lipgloss.JoinVertical(lipgloss.Left, topBar, body, footer)

	// Primary overlays (db viewer, create/delete dialogs). Rendered before help
	// so the help panel always sits on top.
	if m.actionMenu != nil || m.platformPicker != nil || m.createIOSModal != nil || m.createAndModal != nil || m.deleteAlert != nil || m.deleteAppAlert != nil || m.closeAppAlert != nil || m.installAppModal != nil || m.dbViewerModal != nil || m.rnOptionsModal != nil || m.textPromptModal != nil || m.uploadFolder != nil || m.uploadPicker != nil || m.replaceAlert != nil {
		var overlayStr string
		switch {
		case m.replaceAlert != nil:
			overlayStr = m.replaceAlert.View()
		case m.uploadFolder != nil:
			overlayStr = m.uploadFolder.View()
		case m.uploadPicker != nil:
			overlayStr = m.uploadPicker.View()
		case m.dbViewerModal != nil:
			overlayStr = m.dbViewerModal.View()
		case m.textPromptModal != nil:
			overlayStr = m.textPromptModal.View()
		case m.rnOptionsModal != nil:
			overlayStr = m.rnOptionsModal.View()
		case m.actionMenu != nil:
			overlayStr = m.actionMenu.View()
		case m.platformPicker != nil:
			overlayStr = m.platformPicker.View()
		case m.createIOSModal != nil:
			overlayStr = m.createIOSModal.View()
		case m.createAndModal != nil:
			overlayStr = m.createAndModal.View()
		case m.installAppModal != nil:
			overlayStr = m.installAppModal.View()
		case m.deleteAppAlert != nil:
			overlayStr = m.deleteAppAlert.View()
		case m.closeAppAlert != nil:
			overlayStr = m.closeAppAlert.View()
		default:
			overlayStr = m.deleteAlert.View()
		}
		mW := lipgloss.Width(overlayStr)
		mH := lipgloss.Height(overlayStr)
		x := max((m.width-mW)/2, 0)
		y := max((m.height-mH)/2, 0)
		m.layout.overlay = rect{x: x, y: y, w: mW, h: mH}
		bg := lipgloss.NewLayer(baseStr)
		fg := lipgloss.NewLayer(overlayStr).X(x).Y(y).Z(1)
		if m.dbViewerModal != nil && m.replaceAlert == nil {
			scrim := lipgloss.NewLayer(m.dbViewerModal.ScrimView()).Z(0)
			baseStr = lipgloss.NewCompositor(bg, scrim, fg).Render()
		} else {
			baseStr = lipgloss.NewCompositor(bg, fg).Render()
		}
	}

	// Device-info sheet: full-height layer pinned to the right edge. Nothing
	// beneath reflows.
	if m.infoOverlay != nil {
		overlayStr := m.infoOverlay.View()
		oW := lipgloss.Width(overlayStr)
		x := max(m.width-oW, 0)
		bg := lipgloss.NewLayer(baseStr)
		fg := lipgloss.NewLayer(overlayStr).X(x).Y(0).Z(1)
		baseStr = lipgloss.NewCompositor(bg, fg).Render()
	}

	// Doctor sheet: same placement as the device-info sheet.
	if m.doctorOverlay != nil {
		overlayStr := m.doctorOverlay.View()
		x := max(m.width-lipgloss.Width(overlayStr), 0)
		bg := lipgloss.NewLayer(baseStr)
		fg := lipgloss.NewLayer(overlayStr).X(x).Y(0).Z(1)
		baseStr = lipgloss.NewCompositor(bg, fg).Render()
	}

	// Help overlay is always the topmost layer so it appears over the db viewer.
	if m.helpOverlay != nil {
		overlayStr := m.helpOverlay.View(m.width)
		mW := lipgloss.Width(overlayStr)
		mH := lipgloss.Height(overlayStr)
		x := max((m.width-mW)/2, 0)
		y := max((m.height-mH)/2, 0)
		bg := lipgloss.NewLayer(baseStr)
		fg := lipgloss.NewLayer(overlayStr).X(x).Y(y).Z(1)
		baseStr = lipgloss.NewCompositor(bg, fg).Render()
	}

	return m.newView(baseStr)
}

// newView wraps rendered content with the terminal features every frame
// declares.
func (m model) newView(content string) tea.View {
	v := tea.NewView(content)
	v.AltScreen = true
	v.MouseMode = tea.MouseModeCellMotion
	v.WindowTitle = "Simmer"
	v.BackgroundColor = ui.ColorBg
	v.KeyboardEnhancements.ReportAllKeysAsEscapeCodes = true
	// Reporting every key as an escape code drops the typed character: Shift+/
	// arrives as "/" + Shift unless the terminal also sends the text (or the
	// shifted key), so "?" would never reach the help binding.
	v.KeyboardEnhancements.ReportAssociatedText = true
	v.KeyboardEnhancements.ReportAlternateKeys = true
	return v
}
