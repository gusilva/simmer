package app

import (
	"context"
	"errors"
	"os"
	"path"
	"path/filepath"

	"simmer/internal/device"
	"simmer/internal/ui"

	tea "charm.land/bubbletea/v2"
)

type uploadSourceMsg struct {
	ui.UploadSourceMsg
	ctx     context.Context
	replace bool
}

type uploadFolderListedMsg struct {
	dir     string
	entries []device.FileNode
	err     error
}

func (m model) listUploadFolderCmd(dev device.Device, dir string) tea.Cmd {
	sess := m.sess
	return func() tea.Msg {
		node, err := sess.FileTree(context.Background(), dev, device.Directory(dir), device.OneLevel)
		return uploadFolderListedMsg{dir: dir, entries: node.Children, err: err}
	}
}

type uploadDoneMsg struct {
	uploadSourceMsg
	result error
}

func (m *model) endUpload() {
	if m.stopUpload != nil {
		m.stopUpload()
		m.stopUpload = nil
	}
}

// openUploadPicker starts where the last upload came from, or in ~/Downloads.
func (m *model) openUploadPicker(dev device.Device, dir string) tea.Cmd {
	start := m.uploadFrom
	if start == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			home = "."
		}
		start = filepath.Join(home, "Downloads")
		if info, err := os.Stat(start); err != nil || !info.IsDir() {
			start = home
		}
	}
	modal, cmd := ui.NewUploadPickerModal(dev, dir, start)
	m.uploadPicker = &modal
	return cmd
}

func (m *model) cancelUpload() tea.Cmd {
	m.uploadFolder, m.uploadPicker, m.replaceAlert, m.pendingReplace = nil, nil, nil, uploadSourceMsg{}
	m.endUpload()
	return m.setStatus("Upload canceled", ui.StatusInfo)
}

func (m *model) startUpload(msg ui.UploadSourceMsg) tea.Cmd {
	m.uploadPicker = nil
	if m.stopUpload != nil {
		return nil
	}
	m.uploadFrom = filepath.Dir(msg.Local)
	ctx, cancel := context.WithCancel(context.Background())
	m.stopUpload = cancel
	return m.transfer(uploadSourceMsg{UploadSourceMsg: msg, ctx: ctx})
}

func (m *model) replaceConfirmed() tea.Cmd {
	if m.replaceAlert == nil {
		return nil
	}
	src := m.pendingReplace
	m.replaceAlert, m.pendingReplace = nil, uploadSourceMsg{}
	src.replace = true
	return m.transfer(src)
}

func (m model) sameFilesDevice(d device.Device) bool {
	a := m.mainPane.ActiveDevice()
	return a != nil && a.ID == d.ID && a.Kind == d.Kind && a.Platform == d.Platform
}

func (m *model) transfer(src uploadSourceMsg) tea.Cmd {
	if !m.sameFilesDevice(src.Device) {
		return m.cancelUpload()
	}
	m.statusSeq++ // keep this status until the copy finishes, not just for four seconds
	m.status, m.statusKind = "Uploading "+filepath.Base(src.Local)+"…", ui.StatusInfo
	sess := m.sess
	return func() tea.Msg {
		err := sess.UploadFile(src.ctx, src.Device, src.Local, src.Dir, src.replace)
		return uploadDoneMsg{uploadSourceMsg: src, result: err}
	}
}

func (m *model) uploadFinished(msg uploadDoneMsg) tea.Cmd {
	if errors.Is(msg.result, device.ErrUploadExists) && !msg.replace && m.sameFilesDevice(msg.Device) {
		alert := ui.NewReplaceFileAlert(msg.Device, path.Join(msg.Dir, filepath.Base(msg.Local)))
		m.replaceAlert, m.pendingReplace = &alert, msg.uploadSourceMsg
		m.status = ""
		return nil
	}
	m.endUpload()
	if msg.result != nil {
		m.errs = append(m.errs, msg.result)
		return m.setStatus("Upload failed: "+errPreview(msg.result), ui.StatusErr)
	}
	status := m.setStatus("Uploaded "+filepath.Base(msg.Local)+" to "+msg.Device.Name, ui.StatusOk)
	if !m.sameFilesDevice(msg.Device) {
		return status
	}
	return tea.Batch(status, m.loadSubtreeCmd(msg.Device, msg.Dir))
}
