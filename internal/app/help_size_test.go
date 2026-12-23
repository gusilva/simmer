package app

import (
	"strings"
	"testing"

	"charm.land/bubbles/v2/help"

	"simmer/internal/ui"
)

// Help must fit the smallest supported terminal with every key still on screen.
func TestLayout_HelpFitsAndListsEveryKey(t *testing.T) {
	files := sizedModel(t, minTermWidth, minTermHeight, false)
	files.mainPane.ShowFilesPanel()
	_, androidFiles := files.mainPane.HelpKeyMap()

	for name, keys := range map[string]help.KeyMap{
		"sidebar":       ui.SidebarKeys,
		"apps":          ui.MainPaneAppsKeys,
		"files":         androidFiles,
		"db viewer":     ui.DBViewerKeys,
		"upload folder": ui.UploadFolderKeys,
		"upload file":   ui.UploadPickerKeys,
		"install":       ui.InstallPickerKeys,
		"info":          ui.InfoOverlayKeys,
		"doctor":        ui.DoctorOverlayKeys,
		"rn options":    ui.RNOptionsKeys,
	} {
		t.Run(name, func(t *testing.T) {
			for _, sz := range [][2]int{{minTermWidth, minTermHeight}, {120, 40}, {200, 60}} {
				m := sizedModel(t, sz[0], sz[1], false)
				h := ui.NewHelpOverlay("Help", keys)
				m.helpOverlay = &h
				frame := assertFrame(t, m)
				for _, group := range keys.FullHelp() {
					for _, b := range group {
						if d := b.Help().Desc; b.Enabled() && !strings.Contains(frame, d) {
							t.Errorf("%v: %q is not on screen:\n%s", sz, d, frame)
						}
					}
				}
			}
		})
	}
}
