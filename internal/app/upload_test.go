package app

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"simmer/internal/device"
	"simmer/internal/ui"
)

func TestUploadDialogsAndConflict(t *testing.T) {
	// Never open a real GUI or contact adb. Exercise the same commands the
	// model schedules, including the hand-off after an existing-file result.
	bin := t.TempDir()
	script := `#!/bin/sh
case "$2" in
  *'choose file'*) printf '%s\n' '/tmp/My File ';;
  *'default button "Cancel"'*) printf '%s\n' "$DIALOG_REPLY";;
  *) exit 1;;
esac`
	if err := os.WriteFile(filepath.Join(bin, "osascript"), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	dev := device.Device{ID: "chosen", Platform: device.PlatformAndroid, Status: device.StatusRunning}
	m := newTestModel()
	m.mainPane.SetDevice(&dev, nil)
	next, _ := m.update(ui.ChooseUploadMsg{Device: dev, Dir: "/sdcard/Books"})
	m = next.(model)
	if m.textPromptModal == nil {
		t.Fatal("expected the destination folder prompt")
	}
	next, cmd := m.update(ui.TextPromptSubmittedMsg{Kind: ui.TextPromptUploadDir, Device: dev, Value: " /sdcard/Books/ "})
	src := cmd().(uploadSourceMsg)
	if src.Dir != "/sdcard/Books" {
		t.Fatalf("destination = %q", src.Dir)
	}
	m = next.(model)
	defer m.endUpload()
	if src.err != nil || src.local != "/tmp/My File " {
		t.Fatalf("chooser = %q, %v", src.local, src.err)
	}
	for _, reply := range []string{"", "Replace"} {
		t.Setenv("DIALOG_REPLY", reply)
		cmd = m.uploadFinished(uploadDoneMsg{uploadSourceMsg: src, result: device.ErrUploadExists})
		confirmed := cmd().(uploadSourceMsg)
		if confirmed.err != nil || confirmed.replace != (reply == "Replace") || (confirmed.local == "") != (reply == "") || confirmed.Dir != src.Dir || confirmed.Device.ID != src.Device.ID {
			t.Fatalf("confirmation = %+v", confirmed)
		}
	}
}

func TestUploadDoesNotRetargetOrRefreshAnotherDevice(t *testing.T) {
	a := device.Device{ID: "A", Platform: device.PlatformAndroid, Status: device.StatusRunning}
	b := a
	b.ID = "B"
	m := newTestModel()
	m.mainPane.SetDevice(&b, nil)
	src := uploadSourceMsg{ChooseUploadMsg: ui.ChooseUploadMsg{Device: a, Dir: "/sdcard/Download"}, ctx: context.Background(), local: "/tmp/input"}
	m.uploadChosen(src)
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
