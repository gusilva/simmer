package device

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strings"
	"unicode"

	"simmer/internal/logging"
)

// ErrUploadExists means an ordinary file occupies the destination. Only this
// error can be retried with replace=true after confirmation.
var ErrUploadExists = errors.New("file already exists")

// uploadStorageRoot recognises public folders, not the underlying /data/media
// backing store or Android's per-app areas. Never clean traversal into scope.
func uploadStorageRoot(dir string) string {
	if path.Clean(dir) != dir || strings.IndexFunc(dir, unicode.IsControl) >= 0 {
		return ""
	}
	base := "/sdcard"
	if dir != base && !strings.HasPrefix(dir, base+"/") {
		const prefix = "/storage/emulated/"
		user, _, _ := strings.Cut(strings.TrimPrefix(dir, prefix), "/")
		if !strings.HasPrefix(dir, prefix) || user == "" || strings.Trim(user, "0123456789") != "" {
			return ""
		}
		base = prefix + user
	}
	rel := strings.ToLower(strings.TrimPrefix(dir, base)) + "/"
	if strings.HasPrefix(rel, "/android/data/") || strings.HasPrefix(rel, "/android/obb/") {
		return ""
	}
	return base
}

// CanUploadTo is the Files panel's destination rule, shared with the writer.
func CanUploadTo(dev Device, dir string) bool {
	return dev.Platform == PlatformAndroid && dev.Status == StatusRunning && uploadStorageRoot(dir) != ""
}

// UploadAndroidFile streams one regular file to a directory already present
// on dev. No root switch, package context, or implicit directory creation.
func UploadAndroidFile(ctx context.Context, logger *logging.Logger, dev Device, local, dir string, replace bool) error {
	if !CanUploadTo(dev, dir) || dev.ID == "" {
		return errors.New("select a shared-storage folder on a running Android device")
	}
	name := filepath.Base(local)
	if !filepath.IsAbs(local) || name == "." || name == ".." || strings.IndexFunc(name, unicode.IsControl) >= 0 {
		return errors.New("invalid source filename")
	}
	info, err := os.Stat(local)
	if err != nil {
		return fmt.Errorf("inspect source: %w", err)
	}
	if !info.Mode().IsRegular() {
		return errors.New("choose a regular file, not a folder or special file")
	}
	f, err := os.Open(local)
	if err != nil {
		return fmt.Errorf("open source: %w", err)
	}
	defer func() { _ = f.Close() }()
	serial, err := resolveAndroidSerial(ctx, dev.ID)
	if err != nil {
		return err
	}
	cmd := exec.CommandContext(ctx, "adb", "-s", serial, "shell", "-T", androidUploadCmd(uploadStorageRoot(dir), dir, name, info.Size(), replace))
	cmd.Stdin = f
	out, err := cmd.CombinedOutput()
	logger.LogExec("adb", []string{"-s", serial, "shell", "<upload>", dir, name}, string(out), err)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) && exit.ExitCode() == 73 {
			return ErrUploadExists
		}
		return fmt.Errorf("write file: %s (%w)", strings.TrimSpace(string(out)), err)
	}
	// Older adb shells may not propagate a remote command's exit code.
	// Report success only when the device confirms the final move.
	if strings.TrimSpace(string(out)) != "uploaded" {
		return fmt.Errorf("device did not confirm upload: %s", strings.TrimSpace(string(out)))
	}
	return nil
}

// Stage in the destination so an interrupted copy cannot truncate an existing
// file. Stage under its final basename and move into the current directory:
// even older toybox builds without mv -T then target exactly ./name.
func androidUploadCmd(root, dir, name string, size int64, replace bool) string {
	flag := "-n"
	if replace {
		flag = "-f"
	}
	return fmt.Sprintf(`set -e
cd -P %s
base=$PWD
cd -P %s
[ "$PWD" = "$base"%s ] || { echo 'destination follows a symlink'; exit 1; }
dst=%s
check_target() {
  if [ -L "$dst" ] || { [ -e "$dst" ] && [ ! -f "$dst" ]; }; then
    echo 'destination is a directory or not a regular file'; exit 1
  fi
  if [ -f "$dst" ] && [ %s = '-n' ]; then exit 73; fi
}
check_target
tmp=$(mktemp -d ./.simmer-upload.XXXXXXXX)
trap 'rm -f "$tmp/$dst"; rmdir "$tmp"' EXIT
cat > "$tmp/$dst"
[ "$(wc -c < "$tmp/$dst")" -eq %d ] || { echo 'incomplete upload'; exit 1; }
check_target
mv %s "$tmp/$dst" .
[ ! -e "$tmp/$dst" ] || exit 73
echo uploaded`, sqSingleQuote(root), sqSingleQuote(dir), sqSingleQuote(strings.TrimPrefix(dir, root)), sqSingleQuote("./"+name), flag, size, flag)
}
