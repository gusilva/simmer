package ui

import (
	"errors"
	"testing"

	tea "charm.land/bubbletea/v2"

	"simmer/internal/device"
)

func TestUploadFolderModal(t *testing.T) {
	dev := device.Device{ID: "a", Platform: device.PlatformAndroid, Status: device.StatusRunning}
	press := func(m UploadFolderModal, keys ...rune) (UploadFolderModal, tea.Msg) {
		var cmd tea.Cmd
		for _, code := range keys {
			msg := tea.KeyPressMsg{Code: code}
			if code != tea.KeyEnter && code != tea.KeySpace {
				msg.Text = string(code)
			}
			m, cmd = m.Update(msg)
		}
		if cmd == nil {
			return m, nil
		}
		return m, cmd()
	}
	folder := func(name string) device.FileNode { return device.FileNode{Name: name, IsDir: true} }

	m, _ := NewUploadFolderModal(dev, "/sdcard/Android")
	if _, msg := press(m, tea.KeyEnter); msg != nil {
		t.Fatalf("chose a folder that is still loading: %v", msg)
	}
	m.SetListing("/sdcard/elsewhere", []device.FileNode{folder("stale")}, nil)
	m.SetListing("/sdcard/Android", []device.FileNode{
		folder(".cache"), {Name: "file"}, folder("data"), folder("media"), folder("obb"),
	}, nil)

	// Enter on the first row chooses the folder being browsed.
	if _, msg := press(m, tea.KeyEnter); msg.(UploadFolderMsg).Dir != "/sdcard/Android" {
		t.Fatalf("chose %v", msg)
	}
	// Only "media" is listed: no file, hidden or app-private folder.
	if _, msg := press(m, 'j', 'j', tea.KeySpace); msg.(UploadFolderMsg).Dir != "/sdcard/Android/media" {
		t.Fatalf("chose %v", msg)
	}
	if _, msg := press(m, '.', 'j', tea.KeySpace); msg.(UploadFolderMsg).Dir != "/sdcard/Android/.cache" {
		t.Fatalf("chose %v", msg)
	}

	child, msg := press(m, 'j', tea.KeyEnter)
	if msg.(RequestUploadFolderMsg).Dir != "/sdcard/Android/media" {
		t.Fatalf("opened %v", msg)
	}
	child.SetListing("/sdcard/Android/media", nil, errors.New("no such folder"))
	if _, msg := press(child, tea.KeyEnter); msg != nil {
		t.Fatalf("chose an unreadable folder: %v", msg)
	}

	// Back stops at the top of shared storage.
	top, msg := press(m, 'h')
	if msg.(RequestUploadFolderMsg).Dir != "/sdcard" {
		t.Fatalf("back to %v", msg)
	}
	if _, msg := press(top, 'h'); msg != nil {
		t.Fatalf("left shared storage: %v", msg)
	}
}
