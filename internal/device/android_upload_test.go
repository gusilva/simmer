package device

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestUploadDestination(t *testing.T) {
	d := Device{Platform: PlatformAndroid, Status: StatusRunning}
	for _, tc := range []struct {
		dir string
		ok  bool
	}{
		{"/storage/emulated/0", true}, {"/sdcard/Download", true}, {"/storage/emulated/10/Owner's books", true},
		{"/sdcard/Android/media", true}, {"/sdcard/Android/Data/app/files", false}, {"/storage/emulated/0/Android/obb", false},
		{"/storage/emulated", false}, {"/storage/emulated/zero", false}, {"/storage/emulated/0/../0", false},
		{"/sdcard-not", false}, {"/data/media/0", false}, {"", false}, {"/", false}, {"/data/data/com.example", false},
	} {
		if got := CanUploadTo(d, tc.dir); got != tc.ok {
			t.Errorf("CanUploadTo(%q) = %t", tc.dir, got)
		}
	}
}

// Run the actual device-side command under sh in a disposable storage root.
// This also checks byte preservation and that errors leave no staging files.
func TestAndroidUploadCommand(t *testing.T) {
	const name = "Owner's $notes (1).bin"
	const payload = "hello\x00\r\n\xffworld"
	for _, tc := range []struct {
		name, existing string
		replace        bool
		size           int64
		wantStatus     int
		want           string
	}{
		{"new", "", false, int64(len(payload)), 0, payload},
		{"exists", "original", false, int64(len(payload)), 73, "original"},
		{"replace", "original", true, int64(len(payload)), 0, payload},
		{"incomplete", "original", true, 999, 1, "original"},
		{"folder", "dir", true, int64(len(payload)), 1, "dir"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			dir := filepath.Join(root, "User's files")
			if err := os.Mkdir(dir, 0700); err != nil {
				t.Fatal(err)
			}
			dst := filepath.Join(dir, name)
			switch tc.existing {
			case "dir":
				if err := os.Mkdir(dst, 0700); err != nil {
					t.Fatal(err)
				}
			case "":
			default:
				if err := os.WriteFile(dst, []byte(tc.existing), 0600); err != nil {
					t.Fatal(err)
				}
			}
			cmd := exec.Command("sh", "-c", androidUploadCmd(root, dir, name, tc.size, tc.replace))
			cmd.Stdin = strings.NewReader(payload)
			out, err := cmd.CombinedOutput()
			if cmd.ProcessState == nil || cmd.ProcessState.ExitCode() != tc.wantStatus {
				t.Fatalf("status: %v (%s)", err, out)
			}
			if tc.want == "dir" {
				entries, err := os.ReadDir(dst)
				if err != nil || len(entries) != 0 {
					t.Fatalf("wrote inside directory: %v, %v", entries, err)
				}
			} else if b, err := os.ReadFile(dst); err != nil || string(b) != tc.want {
				t.Fatalf("destination = %q, %v", b, err)
			}
			entries, err := os.ReadDir(dir)
			if err != nil || len(entries) != 1 {
				t.Fatalf("unexpected entries: %v, %v", entries, err)
			}
		})
	}
}

func TestUploadRejectsFolderBeforeADB(t *testing.T) {
	d := Device{Platform: PlatformAndroid, Status: StatusRunning, ID: "unused"}
	err := UploadAndroidFile(context.Background(), nil, d, t.TempDir(), "/sdcard/Download", false)
	if err == nil || !strings.Contains(err.Error(), "regular file") || errors.Is(err, ErrUploadExists) {
		t.Fatalf("upload directory: %v", err)
	}
}
