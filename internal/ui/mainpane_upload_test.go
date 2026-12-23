package ui

import (
	"testing"

	tea "charm.land/bubbletea/v2"

	"simmer/internal/device"
)

func TestFilesUploadAction(t *testing.T) {
	for _, tc := range []struct {
		name, path                 string
		platform                   device.Platform
		dir, running, search, want bool
		wantDir                    string
	}{
		{"shared folder", "/sdcard/Pictures", device.PlatformAndroid, true, true, false, true, "/sdcard/Pictures"},
		{"file", "/sdcard/readme", device.PlatformAndroid, false, true, false, true, DefaultUploadDir},
		{"app storage", "/data/data/com.example", device.PlatformAndroid, true, true, false, true, DefaultUploadDir},
		{"iOS", "/sdcard/Download", device.PlatformIOS, true, true, false, false, ""},
		{"offline", "/sdcard/Download", device.PlatformAndroid, true, false, false, false, ""},
		{"hidden by search", "/sdcard/Download", device.PlatformAndroid, true, true, true, false, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := NewMainPane()
			dev := device.Device{Platform: tc.platform, ID: "active"}
			if tc.running {
				dev.Status = device.StatusRunning
			}
			m.SetDevice(&dev, &device.FileNode{Children: []device.FileNode{{Path: tc.path, IsDir: tc.dir}}})
			m.panel = panelFiles
			m.fileSearch.active = tc.search
			_, keys := m.HelpKeyMap()
			if hasHelp(flatHelp(keys), "upload file…") != tc.want {
				t.Error("unexpected help for upload")
			}
			_, cmd := m.Update(tea.KeyPressMsg{Code: 'u', Text: "u"})
			if (cmd != nil) != tc.want {
				t.Fatalf("upload available: %t", cmd != nil)
			}
			if cmd != nil {
				msg := cmd().(ChooseUploadMsg)
				if msg.Dir != tc.wantDir || msg.Device.ID != "active" {
					t.Fatalf("target = %+v", msg)
				}
			}
		})
	}
}
