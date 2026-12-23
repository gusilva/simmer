package app

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode"

	tea "charm.land/bubbletea/v2"

	"simmer/internal/device"
	"simmer/internal/ui"
)

// press drives a key through the model and delivers the message it produced.
func press(t *testing.T, m model, code rune) (model, tea.Cmd) {
	t.Helper()
	msg := tea.KeyPressMsg{Code: code}
	if unicode.IsPrint(code) {
		msg.Text = string(code)
	}
	next, cmd := m.update(msg)
	return next.(model), cmd
}

// openPicker runs the flow up to a picker listing $HOME/Downloads.
func openPicker(t *testing.T, m model, dev device.Device) model {
	t.Helper()
	next, cmd := m.update(ui.ChooseUploadMsg{Device: dev, Dir: "/sdcard/Books"})
	m = next.(model)
	if m.uploadFolder == nil || cmd().(ui.RequestUploadFolderMsg).Dir != "/sdcard/Books" {
		t.Fatal("expected the folder picker in the suggested folder")
	}
	next, _ = m.update(uploadFolderListedMsg{dir: "/sdcard/Books"})
	m, cmd = press(t, next.(model), tea.KeyEnter)
	next, cmd = m.update(cmd())
	m = next.(model)
	if m.uploadPicker == nil {
		t.Fatal("expected the file picker")
	}
	next, _ = m.update(cmd()) // the directory listing
	return next.(model)
}

func TestUploadPickerAndConflict(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	downloads := filepath.Join(home, "Downloads")
	if err := os.MkdirAll(downloads, 0o700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{".env", "My File "} {
		if err := os.WriteFile(filepath.Join(downloads, name), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	dev := device.Device{ID: "chosen", Platform: device.PlatformAndroid, Status: device.StatusRunning}
	m := newTestModel()
	m.mainPane.SetDevice(&dev, nil)

	// Hidden files are listed only after ".".
	m = openPicker(t, m, dev)
	_, cmd := press(t, m, tea.KeyEnter)
	if got := cmd().(ui.UploadSourceMsg).Local; got != filepath.Join(downloads, "My File ") {
		t.Fatalf("chosen = %q", got)
	}
	m, cmd = press(t, m, '.')
	next, _ := m.update(cmd())
	_, cmd = press(t, next.(model), tea.KeyEnter)
	chosen := cmd().(ui.UploadSourceMsg)
	if chosen.Local != filepath.Join(downloads, ".env") || chosen.Dir != "/sdcard/Books" {
		t.Fatalf("chosen = %+v", chosen)
	}

	// esc abandons the upload.
	m, cmd = press(t, m, tea.KeyEscape)
	next, _ = m.update(cmd())
	m = next.(model)
	if m.uploadPicker != nil || !strings.Contains(m.status, "canceled") {
		t.Fatalf("picker still open, status %q", m.status)
	}

	next, _ = m.update(chosen)
	m = next.(model)
	if m.uploadFrom != downloads || m.stopUpload == nil {
		t.Fatalf("upload not started: from %q", m.uploadFrom)
	}
	src := uploadSourceMsg{UploadSourceMsg: chosen, ctx: context.Background()}
	conflict := func() model {
		m.uploadFinished(uploadDoneMsg{uploadSourceMsg: src, result: device.ErrUploadExists})
		if m.replaceAlert == nil {
			t.Fatal("expected the replace alert")
		}
		return m
	}

	// Cancel has the focus, and no letter replaces.
	a := conflict()
	if _, cmd := press(t, a, 'y'); cmd != nil {
		t.Fatal("y must not answer the alert")
	}
	a, cmd = press(t, a, tea.KeyEnter)
	next, _ = a.update(cmd())
	if a = next.(model); a.replaceAlert != nil || a.stopUpload != nil {
		t.Fatal("cancel left the upload pending")
	}

	m.stopUpload = func() {}
	b := conflict()
	b, _ = press(t, b, tea.KeyTab)
	b, cmd = press(t, b, tea.KeyEnter)
	next, transfer := b.update(cmd())
	if b = next.(model); b.replaceAlert != nil || transfer == nil || !strings.Contains(b.status, "Uploading") {
		t.Fatalf("replace did not retry: status %q", b.status)
	}
}

func TestUploadDoesNotRetargetOrRefreshAnotherDevice(t *testing.T) {
	a := device.Device{ID: "A", Platform: device.PlatformAndroid, Status: device.StatusRunning}
	b := a
	b.ID = "B"
	m := newTestModel()
	m.mainPane.SetDevice(&b, nil)
	src := uploadSourceMsg{UploadSourceMsg: ui.UploadSourceMsg{Device: a, Dir: "/sdcard/Download", Local: "/tmp/input"}, ctx: context.Background()}
	m.transfer(src)
	if !strings.Contains(m.status, "canceled") {
		t.Fatal(m.status)
	}
	root := device.FileNode{Path: "/sdcard", Children: []device.FileNode{{Path: src.Dir, IsDir: true}}}
	m.mainPane.SetTree(&root)
	m.update(subtreeMsg{device: a, path: src.Dir, node: device.FileNode{Children: []device.FileNode{{Name: "wrong device"}}}})
	if len(root.Children[0].Children) != 0 {
		t.Fatal("stale upload refresh modified another tree")
	}
}
