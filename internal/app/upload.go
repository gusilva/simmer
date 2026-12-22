package app

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"

	"simmer/internal/device"
	"simmer/internal/ui"

	tea "charm.land/bubbletea/v2"
)

// Both dialogs return an empty string on user cancellation. Paths and device
// names are arguments, never AppleScript source. Only strip osascript's own
// line ending; a space at the end of a chosen filename belongs to the file.
const chooseUploadScript = `on run argv
activate
try
  return POSIX path of (choose file with prompt ("Upload one file to " & item 1 of argv))
on error number -128
  return ""
end try
end run`

const replaceUploadScript = `on run argv
activate
try
  display dialog ("Replace the existing file at " & item 1 of argv & "?") buttons {"Cancel", "Replace"} default button "Cancel" cancel button "Cancel" with icon caution
  return "Replace"
on error number -128
  return ""
end try
end run`

type uploadSourceMsg struct {
	ui.ChooseUploadMsg
	ctx     context.Context
	local   string
	replace bool
	err     error
}

type uploadDoneMsg struct {
	uploadSourceMsg
	result error
}

func uploadDialog(ctx context.Context, script, destination string) (string, error) {
	out, err := exec.CommandContext(ctx, "osascript", "-e", script, destination).Output()
	if err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			return "", fmt.Errorf("upload dialog: %s (%w)", strings.TrimSpace(string(exit.Stderr)), err)
		}
		return "", fmt.Errorf("upload dialog: %w", err)
	}
	return strings.TrimSuffix(string(out), "\n"), nil
}

func (m *model) endUpload() {
	if m.stopUpload != nil {
		m.stopUpload()
		m.stopUpload = nil
	}
}

func (m *model) chooseUploadCmd(target ui.ChooseUploadMsg) tea.Cmd {
	ctx, cancel := context.WithCancel(context.Background())
	m.stopUpload = cancel
	return func() tea.Msg {
		local, err := uploadDialog(ctx, chooseUploadScript, target.Device.Name+": "+target.Dir)
		return uploadSourceMsg{ChooseUploadMsg: target, ctx: ctx, local: local, err: err}
	}
}

func confirmReplaceCmd(src uploadSourceMsg) tea.Cmd {
	return func() tea.Msg {
		reply, err := uploadDialog(src.ctx, replaceUploadScript, src.Device.Name+": "+filepath.Join(src.Dir, filepath.Base(src.local)))
		src.err = err
		src.replace = reply == "Replace"
		if !src.replace {
			src.local = ""
		}
		return src
	}
}

func (m model) sameFilesDevice(d device.Device) bool {
	a := m.mainPane.ActiveDevice()
	return a != nil && a.ID == d.ID && a.Kind == d.Kind && a.Platform == d.Platform
}

func (m *model) uploadChosen(src uploadSourceMsg) tea.Cmd {
	if src.err != nil {
		m.endUpload()
		return m.setStatus(errPreview(src.err), ui.StatusErr)
	}
	if src.local == "" || !m.sameFilesDevice(src.Device) {
		m.endUpload()
		return m.setStatus("Upload canceled", ui.StatusInfo)
	}
	m.statusSeq++ // keep this status until the copy finishes, not just for four seconds
	m.status, m.statusKind = "Uploading "+filepath.Base(src.local)+"…", ui.StatusInfo
	sess := m.sess
	return func() tea.Msg {
		err := sess.UploadFile(src.ctx, src.Device, src.local, src.Dir, src.replace)
		return uploadDoneMsg{uploadSourceMsg: src, result: err}
	}
}

func (m *model) uploadFinished(msg uploadDoneMsg) tea.Cmd {
	if errors.Is(msg.result, device.ErrUploadExists) && !msg.replace && m.sameFilesDevice(msg.Device) {
		return confirmReplaceCmd(msg.uploadSourceMsg)
	}
	m.endUpload()
	if msg.result != nil {
		m.errs = append(m.errs, msg.result)
		return m.setStatus("Upload failed: "+errPreview(msg.result), ui.StatusErr)
	}
	status := m.setStatus("Uploaded "+filepath.Base(msg.local)+" to "+msg.Device.Name, ui.StatusOk)
	if !m.sameFilesDevice(msg.Device) {
		return status
	}
	return tea.Batch(status, m.loadSubtreeCmd(msg.Device, msg.Dir))
}

// cleanUploadDir trims what a typed path commonly carries (spaces, a final
// slash) without ever resolving "..", which would widen the destination.
func cleanUploadDir(v string) string {
	v = strings.TrimSpace(v)
	if len(v) > 1 {
		v = strings.TrimRight(v, "/")
	}
	return v
}
