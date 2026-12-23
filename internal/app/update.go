package app

import (
	"io"
	"path/filepath"
	"time"

	"charm.land/bubbles/v2/spinner"
	tea "charm.land/bubbletea/v2"

	"simmer/internal/device"
	"simmer/internal/ui"
	"simmer/internal/ui/dbviewer"
)

func (m model) Init() tea.Cmd {
	cmds := []tea.Cmd{m.fetchDevicesCmd(), scheduleAutoRefresh()}
	if m.views != nil {
		cmds = append(cmds, tea.Tick(ownerCheckInterval, func(time.Time) tea.Msg { return ownerCheckTick{} }))
	}
	if n := m.startupNotice; n != "" {
		cmds = append(cmds, func() tea.Msg { return startupNoticeMsg{text: n} })
	}
	return tea.Batch(cmds...)
}

// Update wraps the regular message handling with the View state: instance
// messages first, then the update itself, then the next resume step and a
// debounced save of whatever changed.
func (m model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	// While the resize prompt is up the user cannot see what a key or click
	// would act on, so only quitting gets through. Everything else — ticks,
	// discovery, streams, resizes — carries on as normal.
	if m.tooSmall() && swallowedWhileTooSmall(msg) {
		return m, nil
	}
	if next, cmd, handled := m.handleInstanceMsg(msg); handled {
		next.syncLive()
		return next, cmd
	}
	if m.restore != nil && isUserInput(msg) {
		m.restore = nil
	}

	res, cmd := m.update(msg)
	next := res.(model)
	next, restoreCmd := next.advanceRestore(msg)
	next.syncLive()
	return next, tea.Batch(cmd, restoreCmd, next.scheduleSave())
}

func swallowedWhileTooSmall(msg tea.Msg) bool {
	switch msg := msg.(type) {
	case tea.KeyPressMsg:
		s := msg.String()
		return s != "q" && s != "ctrl+c"
	case tea.MouseClickMsg, tea.MouseWheelMsg, tea.PasteMsg:
		return true
	}
	return false
}

// syncLive keeps the DB viewer's copy of the instance indicator current.
func (m *model) syncLive() {
	if m.dbViewerModal != nil {
		m.dbViewerModal.SetLive(m.views == nil || m.live)
	}
}

func (m model) update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height

		// Body wrapper applies 1 line of top padding around each panel; pass
		// the remaining height so panels fill exactly.
		bodyH := m.bodyHeight() - 1

		m.sidebar.SetSize(ui.DefaultSidebarWidth, bodyH)

		// Sidebar wrapper: pad 1 left + 1 right around DefaultSidebarWidth.
		// MainPane wrapper: pad 0 left + 1 right around its width.
		mainW := max(m.width-(ui.DefaultSidebarWidth+2)-1, 0)

		m.mainPane.SetSize(mainW, bodyH)
		if m.dbViewerModal != nil {
			m.dbViewerModal.SetSize(m.width, m.height)
		}
		return m, nil

	case tea.KeyPressMsg:
		// ctrl+c always quits, even when an overlay is active.
		if msg.String() == "ctrl+c" {
			m.quitting = true
			m.teardownAppLogging()
			return m, tea.Quit
		}

		// The DB viewer's query editor owns its keys: "?" searches backwards
		// and ctrl+d scrolls in vim, so neither may be taken from it.
		editorKeys := m.dbViewerModal != nil && m.dbViewerModal.EditorFocused() && m.helpOverlay == nil

		// ? toggles context-aware help; esc also closes it.
		if (msg.String() == "?" && !editorKeys) || (msg.String() == "esc" && m.helpOverlay != nil) {
			if m.helpOverlay != nil {
				m.helpOverlay = nil
				return m, nil
			}
			ov := m.contextHelpOverlay()
			m.helpOverlay = &ov
			return m, nil
		}
		// Consume all other keys while help is open.
		if m.helpOverlay != nil {
			return m, nil
		}

		// ctrl+d toggles the DB viewer regardless of focus or overlay state.
		// [TODO] remove it. Used only for testing and debugging.
		if msg.String() == "ctrl+d" && !editorKeys {
			if m.dbViewerModal != nil {
				m.dbViewerModal = nil
				return m, nil
			}
			if m.actionMenu == nil && m.platformPicker == nil && m.createIOSModal == nil && m.createAndModal == nil && m.deleteAlert == nil && m.deleteAppAlert == nil && m.installAppModal == nil && m.rnOptionsModal == nil && m.textPromptModal == nil && m.uploadFolder == nil && m.uploadPicker == nil && m.replaceAlert == nil {
				modal := dbviewer.New(func() tea.Msg { return ui.CancelOverlayMsg{} }, m.sess)
				modal.SetSize(m.width, m.height)
				m.dbViewerModal = &modal
			}
			return m, nil
		}

		// Overlay intercepts all other keys when active.
		if m.replaceAlert != nil {
			updated, cmd := m.replaceAlert.Update(msg)
			m.replaceAlert = &updated
			return m, cmd
		}
		if m.uploadFolder != nil {
			updated, cmd := m.uploadFolder.Update(msg)
			m.uploadFolder = &updated
			return m, cmd
		}
		if m.uploadPicker != nil {
			updated, cmd := m.uploadPicker.Update(msg)
			m.uploadPicker = &updated
			return m, cmd
		}
		if m.actionMenu != nil {
			updated, cmd := m.actionMenu.Update(msg)
			m.actionMenu = &updated
			return m, cmd
		}
		if m.platformPicker != nil {
			updated, cmd := m.platformPicker.Update(msg)
			m.platformPicker = &updated
			return m, cmd
		}
		if m.createIOSModal != nil {
			updated, cmd := m.createIOSModal.Update(msg)
			m.createIOSModal = &updated
			return m, cmd
		}
		if m.createAndModal != nil {
			updated, cmd := m.createAndModal.Update(msg)
			m.createAndModal = &updated
			return m, cmd
		}
		if m.deleteAlert != nil {
			updated, cmd := m.deleteAlert.Update(msg)
			m.deleteAlert = &updated
			return m, cmd
		}
		if m.deleteAppAlert != nil {
			updated, cmd := m.deleteAppAlert.Update(msg)
			m.deleteAppAlert = &updated
			return m, cmd
		}
		if m.closeAppAlert != nil {
			updated, cmd := m.closeAppAlert.Update(msg)
			m.closeAppAlert = &updated
			return m, cmd
		}
		if m.installAppModal != nil {
			updated, cmd := m.installAppModal.Update(msg)
			m.installAppModal = &updated
			return m, cmd
		}
		if m.rnOptionsModal != nil {
			updated, cmd := m.rnOptionsModal.Update(msg)
			m.rnOptionsModal = &updated
			return m, cmd
		}
		if m.textPromptModal != nil {
			updated, cmd := m.textPromptModal.Update(msg)
			m.textPromptModal = &updated
			return m, cmd
		}
		if m.dbViewerModal != nil {
			updated, cmd := m.dbViewerModal.Update(msg)
			m.dbViewerModal = &updated
			return m, cmd
		}
		if m.doctorOverlay != nil {
			updated, cmd := m.doctorOverlay.Update(msg)
			m.doctorOverlay = &updated
			return m, cmd
		}
		// Device-info sheet is modal-ish: it owns the keyboard while open.
		if m.infoOverlay != nil {
			updated, cmd := m.infoOverlay.Update(msg)
			m.infoOverlay = &updated
			return m, cmd
		}

		// Global keys (no overlay active).
		if msg.String() == "q" {
			m.quitting = true
			m.teardownAppLogging()
			return m, tea.Quit
		}

		if m.focus == focusMain {
			// esc unwinds inside the main pane; it hands focus back to the
			// sidebar via ui.ReleaseFocusMsg only when nothing is left to undo.
			var cmd tea.Cmd
			m.mainPane, cmd = m.mainPane.Update(msg)
			return m, cmd
		}

		// focus == focusSidebar. While the filter input is open every key
		// is text, so none of the sidebar's action keys apply.
		if m.sidebar.Filtering() {
			var cmd tea.Cmd
			m.sidebar, cmd = m.sidebar.Update(msg)
			return m, cmd
		}
		switch msg.String() {
		case "r":
			return m, func() tea.Msg { return ui.RefreshDevicesMsg{} }
		case "b":
			sel := m.sidebar.SelectedDevice()
			if sel == nil || sel.Status == device.StatusRunning {
				return m, nil
			}
			dev := *sel
			return m, func() tea.Msg { return ui.StartBootMsg{Device: dev} }
		case "s":
			sel := m.sidebar.SelectedDevice()
			if sel == nil || sel.Status != device.StatusRunning || sel.Kind == device.KindPhysical {
				return m, nil
			}
			return m, m.shutdownDeviceCmd(*sel)
		case "A":
			return m, tea.Batch(m.startAdbServerCmd(), m.setStatus("starting adb server…", ui.StatusInfo))
		case "D":
			ov := ui.NewDoctorOverlay(m.width, m.height)
			m.doctorOverlay = &ov
			return m, m.doctorCmd()
		case "p":
			sel := m.sidebar.SelectedDevice()
			if sel == nil || sel.Status != device.StatusRunning || sel.Platform != device.PlatformAndroid {
				return m, nil
			}
			dev := *sel
			return m, func() tea.Msg { return ui.ShowReversePortMsg{Device: dev} }
		case "space":
			sel := m.sidebar.SelectedDevice()
			if sel == nil || sel.Status != device.StatusRunning {
				return m, nil
			}
			dev := *sel
			return m, func() tea.Msg { return ui.LoadDeviceMsg{Device: dev} }
		}
		var cmd tea.Cmd
		m.sidebar, cmd = m.sidebar.Update(msg)

		return m, cmd

	case tea.PasteMsg, tea.ClipboardMsg:
		if m.dbViewerModal != nil {
			updated, cmd := m.dbViewerModal.Update(msg)
			m.dbViewerModal = &updated
			return m, cmd
		}
		return m, nil

	case spinner.TickMsg:
		if m.installing || m.booting {
			var spinCmd tea.Cmd
			m.installSpinner, spinCmd = m.installSpinner.Update(msg)
			return m, spinCmd
		}
		return m, nil

	case autoRefreshMsg:
		return m, tea.Batch(m.fetchDevicesCmd(), scheduleAutoRefresh())

	case discoveryMsg:
		m.loading = false
		m.errs = msg.Errors
		m.toolVersions = msg.ToolVersions
		m.adbServer = msg.AdbServer
		m.sidebar.SetAdbServer(msg.AdbServer)
		m.lastRefresh = time.Now()

		booted, ios, android := 0, 0, 0
		for _, dev := range msg.Devices {
			if dev.Status == device.StatusRunning {
				booted++
			}
			switch dev.Platform {
			case device.PlatformIOS:
				ios++
			case device.PlatformAndroid:
				android++
			}
		}
		m.bootedCount = booted
		m.iosCount = ios
		m.androidCount = android
		m.sidebar.SetDevices(msg.Devices)
		m.mainPane.SyncActiveDevice(msg.Devices)
		if !m.mainPane.HasDevice() && m.logStream != nil {
			m.teardownAppLogging()
			return m, m.setStatus("app logging stopped: device gone", ui.StatusWarn)
		}
		return m, nil

	case bootResultMsg:
		if msg.err != nil {
			m.booting = false
			m.errs = append(m.errs, msg.err)
			return m, m.setStatus("boot failed: "+errPreview(msg.err), ui.StatusErr)
		}

		m.loading = true

		if msg.device.Platform == device.PlatformAndroid {
			// Emulator registers with adb asynchronously; keep spinner and poll
			// until adb confirms it's running before clearing booting state.
			return m, tea.Batch(m.fetchDevicesCmd(), scheduleBootPoll(msg.device, 15))
		}

		m.booting = false
		return m, tea.Batch(m.fetchDevicesCmd(), m.setStatus("booted "+msg.device.Name, ui.StatusOk))

	case bootPollMsg:
		// Check if the device now shows as running; if so, stop polling.
		for _, dev := range m.sidebar.Devices() {
			if dev.ID == msg.device.ID && dev.Status == device.StatusRunning {
				m.booting = false
				return m, m.setStatus("booted "+msg.device.Name, ui.StatusOk)
			}
		}

		if msg.remaining-1 <= 0 {
			m.booting = false
		}

		return m, tea.Batch(
			m.fetchDevicesCmd(),
			scheduleBootPoll(msg.device, msg.remaining-1),
		)

	case shutdownResultMsg:
		if msg.err != nil {
			m.errs = append(m.errs, msg.err)

			return m, m.setStatus("shutdown failed: "+errPreview(msg.err), ui.StatusErr)
		}

		m.loading = true

		return m, tea.Batch(
			m.fetchDevicesCmd(),
			m.setStatus("shut down "+msg.device.Name, ui.StatusOk),
		)

	case fileTreeMsg:
		if !m.sameFilesDevice(msg.device) {
			return m, nil
		}
		if msg.err != nil {
			m.errs = append(m.errs, msg.err)

			return m, m.setStatus("files load failed: "+errPreview(msg.err), ui.StatusErr)
		}

		m.mainPane.SetTree(&msg.root)

		return m, nil

	case appsListMsg:
		// A previous device's pool is still running until told otherwise.
		m.stopEnrichment()
		m.stopAppEnrich = msg.stop

		if msg.err != nil {
			m.errs = append(m.errs, msg.err)

			return m, m.setStatus("apps load failed: "+errPreview(msg.err), ui.StatusErr)
		}

		m.mainPane.SetApps(msg.apps)

		// Android and physical iOS need slow per-app round-trips (dumpsys
		// for version, an APK pull or AFC lookup for React Native status) —
		// a bounded worker pool fetches those in the background and streams
		// results back one at a time so the list fills in progressively,
		// instead of blocking on them or firing one tea.Cmd per app (which
		// starves a single-device adb/USB connection). Simulator apps are
		// already correct: ListApps checks the local bundle inline.
		return m, waitForAppUpdateCmd(msg.updates)

	case appUpdateMsg:
		if msg.update.Version != "" {
			m.mainPane.SetAppVersion(msg.update.DeviceID, msg.update.BundleID, msg.update.Version)
		}
		if msg.update.ReactNative {
			m.mainPane.SetAppReactNative(msg.update.DeviceID, msg.update.BundleID, true)
		}

		return m, waitForAppUpdateCmd(msg.ch)

	case infoMsg:
		if msg.err != nil {
			m.errs = append(m.errs, msg.err)

			return m, m.setStatus("info load failed: "+errPreview(msg.err), ui.StatusErr)
		}

		m.mainPane.SetInfo(msg.info)
		if m.infoOverlay != nil {
			ov := ui.NewInfoOverlay(msg.device, msg.info, m.width, m.height)
			m.infoOverlay = &ov
		}

		return m, nil

	case ui.ClipboardCopiedMsg:
		if msg.Err != nil {
			m.errs = append(m.errs, msg.Err)

			return m, m.setStatus("copy failed: "+errPreview(msg.Err), ui.StatusErr)
		}

		return m, m.setStatus("copied "+textPreview(msg.Text, 40), ui.StatusOk)

	case ui.AppFocusedMsg:
		return m, m.setStatus("app: "+msg.App.Label(), ui.StatusInfo)

	case clearStatusMsg:
		if int(msg) == m.statusSeq && !m.installing && !m.booting {
			m.status = ""
		}

		return m, nil

	case ui.ChooseUploadMsg:
		if m.stopUpload != nil || !m.sameFilesDevice(msg.Device) {
			return m, nil
		}
		modal, cmd := ui.NewUploadFolderModal(msg.Device, msg.Dir)
		m.uploadFolder = &modal
		return m, cmd

	case ui.RequestUploadFolderMsg:
		return m, m.listUploadFolderCmd(msg.Device, msg.Dir)

	case uploadFolderListedMsg:
		if m.uploadFolder != nil {
			m.uploadFolder.SetListing(msg.dir, msg.entries, msg.err)
		}
		return m, nil

	case ui.UploadFolderMsg:
		m.uploadFolder = nil
		if m.stopUpload != nil || !m.sameFilesDevice(msg.Device) {
			return m, nil
		}
		cmd := m.openUploadPicker(msg.Device, msg.Dir)
		return m, cmd

	case ui.UploadSourceMsg:
		cmd := m.startUpload(msg)
		return m, cmd

	case ui.ConfirmReplaceFileMsg:
		cmd := m.replaceConfirmed()
		return m, cmd

	case uploadDoneMsg:
		cmd := m.uploadFinished(msg)
		return m, cmd

	case ui.RequestFileSearchMsg:
		sel := m.mainPane.ActiveDevice()
		if sel == nil {
			return m, nil
		}

		return m, m.searchFilesCmd(*sel, msg.Target, msg.Query)

	case fileSearchMsg:
		if msg.err != nil {
			m.mainPane.SetFileSearchError(msg.query, errPreview(msg.err))
			m.errs = append(m.errs, msg.err)

			return m, nil
		}

		m.mainPane.SetFileSearchResults(msg.query, msg.matches)

		return m, nil

	case ui.RequestFileTreeAtMsg:
		sel := m.mainPane.ActiveDevice()
		if sel == nil {
			return m, nil
		}
		m.mainPane.ExitFileSearch()
		m.mainPane.SetTreeTarget(device.Directory(msg.Path))

		return m, m.loadTreeAtCmd(*sel, msg.Path)

	case ui.RequestSubtreeMsg:
		sel := m.mainPane.ActiveDevice()
		if sel == nil {
			return m, nil
		}

		return m, m.loadSubtreeCmd(*sel, msg.Path)

	case subtreeMsg:
		if !m.sameFilesDevice(msg.device) {
			return m, nil
		}
		if msg.err != nil {
			m.mainPane.SubtreeFailed(msg.path)
			m.errs = append(m.errs, msg.err)

			return m, m.setStatus("open "+msg.path+" failed: "+errPreview(msg.err), ui.StatusErr)
		}

		m.mainPane.MergeSubtree(msg.path, msg.node)

		return m, nil

	case ui.RequestFileTreeMsg:
		sel := m.mainPane.ActiveDevice()
		if sel == nil {
			return m, nil
		}

		// A target, not an adapter: which storage areas an app owns, and how
		// each is reached, belongs to the device layer.
		target := device.DeviceRoot()
		if msg.App != nil {
			target = device.AppStorage(msg.App.BundleID)
		}
		m.mainPane.SetTreeTarget(target)

		return m, m.loadFileTreeCmd(*sel, target)

	case ui.StopAppLoggingMsg:
		m.teardownAppLogging()
		return m, m.setStatus("app logging stopped", ui.StatusInfo)

	case ui.StartAppLoggingMsg:
		sel := m.sidebar.SelectedDevice()
		if sel == nil {
			return m, nil
		}
		if m.logStream != nil && m.logBundleID == msg.App.BundleID && m.logDeviceID == sel.ID {
			return m, nil
		}
		path := filepath.Join(m.launchDir, logFileName(msg.App))
		return m, m.beginAppLogStream(*sel, msg.App, path)

	case logBatchMsg:
		if msg.bundleID != m.logBundleID || m.logStream == nil || m.logFile == nil {
			return m, nil
		}
		for _, line := range msg.lines {
			if _, err := io.WriteString(m.logFile, line+"\n"); err != nil {
				m.errs = append(m.errs, err)
				m.teardownAppLogging()
				return m, m.setStatus("app logging stopped: "+errPreview(err), ui.StatusErr)
			}
		}
		_ = m.logFile.Sync()
		return m, nextLogBatchCmd(m.logStream, m.logBundleID)

	case logEndedMsg:
		if msg.bundleID != m.logBundleID {
			return m, nil
		}
		m.teardownAppLogging()
		if msg.err != nil {
			m.errs = append(m.errs, msg.err)
			return m, m.setStatus("app logging ended: "+errPreview(msg.err), ui.StatusWarn)
		}
		return m, m.setStatus("app logging ended", ui.StatusInfo)

	case ui.ShowRNOptionsMsg:
		loggingActive := m.mainPane.LoggingBundle() == msg.App.BundleID
		modal := ui.NewRNOptionsModal(msg.Device, msg.App, true, loggingActive)
		m.rnOptionsModal = &modal
		return m, nil

	case ui.RNOptionSelectedMsg:
		m.rnOptionsModal = nil
		switch msg.Option {
		case ui.RNOptionBundler:
			def := defaultBundlerHostPort(msg.Device)
			modal, cmd := ui.NewTextPromptModal(ui.TextPromptBundler, "Bundler Location (host:port)",
				def, def, msg.Device, msg.App, validateHostPort)
			m.textPromptModal = &modal
			return m, cmd
		case ui.RNOptionDevMenu:
			port := portFromHostPort(m.bundlerHostPorts[msg.App.BundleID])
			return m, tea.Batch(m.triggerDevMenuCmd(msg.Device, port), m.setStatus("Triggering dev menu…", ui.StatusInfo))
		case ui.RNOptionLogFile:
			if m.mainPane.LoggingBundle() == msg.App.BundleID {
				m.teardownAppLogging()
				return m, m.setStatus("app logging stopped", ui.StatusInfo)
			}
			modal, cmd := ui.NewTextPromptModal(ui.TextPromptLogPath, "Log File Path",
				"app.log (bare name saves to cwd)", "", msg.Device, msg.App, nil)
			m.textPromptModal = &modal
			return m, cmd
		}
		return m, nil

	case ui.ShowReversePortMsg:
		m.actionMenu = nil
		modal, cmd := ui.NewTextPromptModal(ui.TextPromptReversePort, "Reverse Port (tcp)",
			"8081", "8081", msg.Device, device.App{}, validatePort)
		m.textPromptModal = &modal
		return m, cmd

	case reversePortResultMsg:
		if msg.err != nil {
			m.errs = append(m.errs, msg.err)
			return m, m.setStatus("reverse port failed: "+errPreview(msg.err), ui.StatusErr)
		}
		return m, m.setStatus("Reversed tcp:"+msg.port, ui.StatusOk)

	case ui.TextPromptSubmittedMsg:
		m.textPromptModal = nil
		switch msg.Kind {
		case ui.TextPromptReversePort:
			return m, tea.Batch(m.reversePortCmd(msg.Device, msg.Value), m.setStatus("Reversing tcp:"+msg.Value+"…", ui.StatusInfo))
		case ui.TextPromptBundler:
			m.bundlerHostPorts[msg.App.BundleID] = msg.Value
			return m, tea.Batch(
				m.setBundlerLocationCmd(msg.Device, msg.App, msg.Value),
				m.setStatus("Configuring bundler…", ui.StatusInfo),
			)
		case ui.TextPromptLogPath:
			path := m.resolveLogPath(msg.Value)
			if msg.Device.Platform == device.PlatformIOS && msg.Device.Kind == device.KindPhysical {
				hostPort := m.bundlerHostPorts[msg.App.BundleID]
				return m, tea.Batch(
					m.startConsoleLogCmd(msg.Device, msg.App, path, hostPort),
					m.setStatus("Relaunching "+msg.App.Label()+"…", ui.StatusInfo),
				)
			}
			return m, tea.Batch(
				m.rnStartLoggingCmd(msg.Device, msg.App, path),
				m.setStatus("Relaunching "+msg.App.Label()+"…", ui.StatusInfo),
			)
		}
		return m, nil

	case bundlerConfigResultMsg:
		if msg.err != nil {
			m.errs = append(m.errs, msg.err)
			return m, m.setStatus("bundler config failed: "+errPreview(msg.err), ui.StatusErr)
		}
		return m, m.setStatus("Bundler configured for "+msg.appLabel, ui.StatusOk)

	case devMenuTriggerResultMsg:
		if msg.err != nil {
			m.errs = append(m.errs, msg.err)
			return m, m.setStatus("dev menu trigger failed: "+errPreview(msg.err), ui.StatusErr)
		}
		if msg.device.Platform == device.PlatformIOS && msg.device.Kind == device.KindVirtual {
			// The simulator takes the shake whether or not the app has a dev menu.
			return m, m.setStatus("Shake sent (the menu only opens in debug builds)", ui.StatusInfo)
		}
		return m, m.setStatus("Dev menu triggered", ui.StatusOk)

	case rnLogRelaunchedMsg:
		if msg.err != nil {
			m.errs = append(m.errs, msg.err)
			return m, m.setStatus("relaunch failed: "+errPreview(msg.err), ui.StatusErr)
		}
		return m, m.beginAppLogStream(msg.device, msg.app, msg.path)

	case consoleLogStartedMsg:
		if msg.err != nil {
			m.errs = append(m.errs, msg.err)
			return m, m.setStatus("app logging failed: "+errPreview(msg.err), ui.StatusErr)
		}
		return m, m.attachAppLogStream(msg.device, msg.app, msg.path, msg.stream)

	case ui.RefreshDevicesMsg:
		m.loading = true
		m.errs = nil
		return m, m.fetchDevicesCmd()

	case ui.LoadDeviceMsg:
		// Switching the active device stops any in-flight app logging.
		m.teardownAppLogging()

		m.focus = focusMain
		m.applyFocus()
		m.infoOverlay = nil

		dev := msg.Device
		m.mainPane.SetDevice(&dev, nil)

		return m, tea.Batch(m.loadInfoCmd(dev), m.loadAppsCmd(dev))

	case ui.StartBootMsg:
		m.booting = true
		return m, tea.Batch(
			m.bootDeviceCmd(msg.Device),
			m.setStatus("Booting "+msg.Device.Name+"…", ui.StatusInfo),
			tea.Cmd(m.installSpinner.Tick),
		)

	case ui.PinAppMsg:
		m.mainPane.TogglePinnedApp(msg.App)
		return m, nil

	case ui.ActivateTreeRowMsg:
		return m, m.mainPane.ActivateTreeRow()

	case ui.ActionMenuSelectedMsg:
		m.actionMenu = nil
		return m, msg.Cmd

	case ui.ShowPlatformPickerMsg:
		p := ui.NewPlatformPickerModal()
		m.platformPicker = &p
		return m, nil

	case ui.ConfirmPlatformPickerMsg:
		m.platformPicker = nil
		if msg.Platform == device.PlatformIOS {
			modal, focusCmd := ui.NewCreateSimulatorModal()
			m.createIOSModal = &modal
			return m, tea.Batch(focusCmd, m.fetchDeviceTypesCmd(), m.fetchRuntimesCmd())
		}
		andModal, focusCmd := ui.NewCreateAndroidEmulatorModal()
		m.createAndModal = &andModal
		return m, tea.Batch(focusCmd, m.fetchAndroidSystemImagesCmd(), m.fetchAndroidDeviceProfilesCmd())

	case ui.ShowDeleteSimulatorMsg:
		alert := ui.NewDeleteSimulatorAlert(msg.Device)
		m.deleteAlert = &alert
		return m, nil

	case ui.ShowInstallAppMsg:
		modal, focusCmd := ui.NewInstallAppModal(msg.Device)
		m.installAppModal = &modal
		return m, focusCmd

	case ui.RequestXcodeSchemesMsg:
		return m, m.fetchXcodeSchemesCmd(msg.Path)

	case xcodeSchemesMsg:
		if m.installAppModal != nil {
			if msg.err != nil {
				m.errs = append(m.errs, msg.err)
				m.installAppModal.SetSchemesError(msg.err.Error())
			} else {
				m.installAppModal.SetSchemes(msg.schemes)
			}
		}
		return m, nil

	case ui.ConfirmInstallAppMsg:
		m.installAppModal = nil
		if m.buildStream != nil {
			m.buildStream.Stop()
			m.buildStream = nil
		}
		m.installing = true
		return m, tea.Batch(
			m.startInstallCmd(msg.Device, msg.Path, msg.Scheme),
			m.setStatus("Starting build…", ui.StatusInfo),
			tea.Cmd(m.installSpinner.Tick),
		)

	case buildStartedMsg:
		m.buildStream = msg.stream
		m.buildDeviceID = msg.device.ID
		return m, nextBuildEventCmd(msg.stream, msg.device.ID)

	case buildEventMsg:
		if m.buildStream == nil || msg.deviceID != m.buildDeviceID {
			return m, nil
		}
		return m, tea.Batch(
			m.setStatus(msg.text, ui.StatusInfo),
			nextBuildEventCmd(m.buildStream, msg.deviceID),
		)

	case buildDoneMsg:
		stream := m.buildStream
		m.buildStream = nil
		m.buildDeviceID = ""
		m.installing = false
		if stream != nil {
			stream.Stop()
		}
		if msg.err != nil {
			m.errs = append(m.errs, msg.err)
			return m, m.setStatus("install failed: "+errPreview(msg.err), ui.StatusErr)
		}
		sel := m.sidebar.SelectedDevice()
		var reloadCmd tea.Cmd
		if sel != nil && sel.ID == msg.deviceID {
			reloadCmd = m.loadAppsCmd(*sel)
		}
		return m, tea.Batch(reloadCmd, m.setStatus("Installed & launched", ui.StatusOk))

	case ui.ShowDeleteAppMsg:
		alert := ui.NewDeleteAppAlert(msg.Device, msg.App)
		m.deleteAppAlert = &alert
		return m, nil

	case ui.LaunchAppMsg:
		if msg.Device.Status != device.StatusRunning {
			return m, m.setStatus("Device not running", ui.StatusErr)
		}
		return m, m.launchAppCmd(msg.Device, msg.App)

	case launchAppResultMsg:
		if msg.err != nil {
			m.errs = append(m.errs, msg.err)
			return m, m.setStatus("launch failed: "+errPreview(msg.err), ui.StatusErr)
		}
		return m, m.setStatus("Launched "+msg.appLabel, ui.StatusOk)

	case ui.ShowCloseAppMsg:
		if msg.Device.Status != device.StatusRunning {
			return m, m.setStatus("Device not running", ui.StatusErr)
		}
		alert := ui.NewCloseAppAlert(msg.Device, msg.App)
		m.closeAppAlert = &alert
		return m, nil

	case ui.ConfirmCloseAppMsg:
		m.closeAppAlert = nil
		return m, m.closeAppCmd(msg.Device, msg.App)

	case closeAppResultMsg:
		if msg.err != nil {
			m.errs = append(m.errs, msg.err)
			return m, m.setStatus("close failed: "+errPreview(msg.err), ui.StatusErr)
		}
		return m, m.setStatus("Closed "+msg.appLabel, ui.StatusOk)

	case ui.RequestRebuildMsg:
		dev, app := msg.Device, msg.App
		if dev.Kind != device.KindVirtual || !app.IsLocal() {
			return m, m.setStatus("Not a local build", ui.StatusWarn)
		}

		if dev.Platform == device.PlatformAndroid {
			if path, ok := m.rebuildPaths[app.BundleID]; ok {
				return m, m.startRebuildCmd(dev, app, path, "")
			}
			modal, focusCmd := ui.NewInstallAppModal(dev)
			modal.SetRebuildApp(app)
			m.installAppModal = &modal
			return m, focusCmd
		}

		return m, tea.Batch(m.resolveIOSRebuildCmd(dev, app), m.setStatus("Resolving project…", ui.StatusInfo))

	case rebuildIOSResolvedMsg:
		if msg.err != nil {
			m.errs = append(m.errs, msg.err)
			return m, m.setStatus("rebuild: "+errPreview(msg.err), ui.StatusErr)
		}
		if len(msg.schemes) == 1 {
			return m, m.startRebuildCmd(msg.device, msg.app, msg.path, msg.schemes[0])
		}
		modal := ui.NewInstallAppModalAtScheme(msg.device, msg.path, msg.schemes)
		modal.SetRebuildApp(msg.app)
		m.installAppModal = &modal
		return m, nil

	case ui.ConfirmRebuildMsg:
		m.installAppModal = nil
		if msg.Device.Platform == device.PlatformAndroid {
			m.rebuildPaths[msg.App.BundleID] = msg.Path
		}
		return m, m.startRebuildCmd(msg.Device, msg.App, msg.Path, msg.Scheme)

	case ui.ShowSQLiteViewerMsg:
		modal := dbviewer.New(func() tea.Msg { return ui.CancelOverlayMsg{} }, m.sess)
		modal.SetSize(m.width, m.height)

		fileCmd := modal.SetFile(msg.Device, msg.PackageID, msg.DBPath, msg.DBName)

		m.dbViewerModal = &modal

		return m, fileCmd

	case dbviewer.SQLiteVersionMsg, dbviewer.TablesLoadedMsg, dbviewer.ColumnsLoadedMsg, dbviewer.SchemaColumnsLoadedMsg, dbviewer.FileSavedMsg, dbviewer.QueryResultMsg, dbviewer.SettingsSavedMsg, dbviewer.SettingsCancelMsg, dbviewer.ScriptsLoadedMsg, dbviewer.ScriptLoadedMsg:
		if m.dbViewerModal != nil {
			updated, cmd := m.dbViewerModal.Update(msg)
			m.dbViewerModal = &updated

			return m, cmd
		}

		return m, nil

	case tea.MouseWheelMsg:
		if m.dbViewerModal != nil {
			updated, cmd := m.dbViewerModal.Update(msg)
			m.dbViewerModal = &updated
			return m, cmd
		}
		return m, nil

	case tea.MouseClickMsg:
		if msg.Button != tea.MouseLeft {
			return m, nil
		}

		if m.replaceAlert != nil {
			if !m.layout.overlay.contains(msg.X, msg.Y) {
				return m, func() tea.Msg { return ui.CancelOverlayMsg{} }
			}
			return m, nil
		}

		// dbviewer already handles its own mouse clicks.
		if m.dbViewerModal != nil {
			updated, cmd := m.dbViewerModal.Update(msg)
			m.dbViewerModal = &updated
			return m, cmd
		}

		// Complex modals swallow all clicks — same overlays that intercept
		// every key in the tea.KeyPressMsg case above.
		if m.actionMenu != nil || m.platformPicker != nil || m.createIOSModal != nil || m.createAndModal != nil ||
			m.installAppModal != nil || m.rnOptionsModal != nil || m.textPromptModal != nil || m.uploadFolder != nil || m.uploadPicker != nil ||
			m.infoOverlay != nil || m.doctorOverlay != nil || m.helpOverlay != nil {
			return m, nil
		}

		// Simple alert modals: click outside dismisses, click inside is
		// swallowed
		if m.deleteAlert != nil || m.deleteAppAlert != nil || m.closeAppAlert != nil {
			if !m.layout.overlay.contains(msg.X, msg.Y) {
				return m, func() tea.Msg { return ui.CancelOverlayMsg{} }
			}
			return m, nil
		}

		// No overlay open: hit-test the sidebar / main-pane split and, within
		// whichever was hit, the panel/row under the cursor. A second click on
		// an already-selected row within the double-click threshold opens that
		// row's action menu instead of just reselecting it.
		if m.layout.sidebar.contains(msg.X, msg.Y) {
			m.focus = focusSidebar
			m.applyFocus()
			preID := deviceIdentity(m.sidebar.SelectedDevice())
			m.sidebar.HandleClick(msg.Y - m.layout.sidebar.y - 1)
			sel := m.sidebar.SelectedDevice()
			if m.registerClick(deviceIdentity(sel), preID) && sel != nil {
				m.actionMenu = m.buildDeviceActionMenu(*sel)
			}
			return m, nil
		}
		if m.layout.mainPane.contains(msg.X, msg.Y) {
			m.focus = focusMain
			m.applyFocus()
			preID := m.mainPaneSelectionID()
			m.mainPane.HandleClick(msg.X-m.layout.mainPane.x, msg.Y-m.layout.mainPane.y-1)
			id := m.mainPaneSelectionID()
			if m.registerClick(id, preID) && m.mainPane.ActiveDevice() != nil {
				dev := *m.mainPane.ActiveDevice()
				if m.mainPane.IsFilesPanel() {
					if n := m.mainPane.SelectedTreeNode(); n != nil {
						m.actionMenu = m.buildFileActionMenu(dev, *n)
					}
				} else if a := m.mainPane.SelectedApp(); a != nil {
					m.actionMenu = m.buildAppActionMenu(dev, *a)
				}
			}
			return m, nil
		}
		return m, nil

	case dbviewer.ShowMsg:
		modal := dbviewer.New(func() tea.Msg { return ui.CancelOverlayMsg{} }, m.sess)
		modal.SetSize(m.width, m.height)
		m.dbViewerModal = &modal
		return m, nil

	case ui.CancelOverlayMsg:
		var cancelled tea.Cmd
		if m.uploadFolder != nil || m.uploadPicker != nil || m.replaceAlert != nil {
			cancelled = m.cancelUpload()
		}
		m.actionMenu = nil
		m.platformPicker = nil
		m.createIOSModal = nil
		m.createAndModal = nil
		m.deleteAlert = nil
		m.deleteAppAlert = nil
		m.closeAppAlert = nil
		m.installAppModal = nil
		m.dbViewerModal = nil
		m.rnOptionsModal = nil
		m.textPromptModal = nil
		m.doctorOverlay = nil
		if m.infoOverlay != nil {
			m.infoOverlay = nil
			m.mainPane.SetInfoOpen(false)
		}
		return m, cancelled

	case ui.RunDoctorMsg:
		return m, m.doctorCmd()

	case doctorReportMsg:
		if m.doctorOverlay != nil {
			m.doctorOverlay.SetChecks(msg.checks)
		}
		return m, nil

	case adbServerStartedMsg:
		if msg.err != nil {
			m.errs = append(m.errs, msg.err)
			return m, m.setStatus("adb server failed to start: "+msg.err.Error(), ui.StatusErr)
		}
		m.loading = true
		return m, tea.Batch(m.fetchDevicesCmd(), m.setStatus("adb server started", ui.StatusOk))

	case ui.ShowDeviceInfoMsg:
		ov := ui.NewInfoOverlay(msg.Device, m.mainPane.DeviceInfo(), m.width, m.height)
		m.infoOverlay = &ov
		m.mainPane.SetInfoOpen(true)
		return m, nil

	case ui.ReleaseFocusMsg:
		m.focus = focusSidebar
		m.applyFocus()
		return m, nil

	case ui.RevealedMsg:
		if msg.Err != nil {
			m.errs = append(m.errs, msg.Err)
			return m, m.setStatus("reveal failed: "+errPreview(msg.Err), ui.StatusErr)
		}
		return m, m.setStatus("revealed in Finder", ui.StatusOk)

	case ui.ConfirmCreateSimulatorMsg:
		m.createIOSModal = nil
		return m, m.createIOSSimulatorCmd(msg.Name, msg.DeviceTypeID, msg.RuntimeID)

	case ui.ConfirmCreateAndroidEmulatorMsg:
		m.createAndModal = nil
		return m, m.createAndroidEmulatorCmd(msg.Name, msg.SystemImagePkg, msg.DeviceProfileID)

	case ui.ConfirmDeleteSimulatorMsg:
		m.deleteAlert = nil
		return m, m.deleteDeviceCmd(msg.Device)

	case ui.ConfirmDeleteAppMsg:
		m.deleteAppAlert = nil
		return m, m.deleteAppCmd(msg.Device, msg.App)

	case deleteAppResultMsg:
		if msg.err != nil {
			m.errs = append(m.errs, msg.err)
			return m, m.setStatus("delete app failed: "+errPreview(msg.err), ui.StatusErr)
		}
		if m.logStream != nil && m.logDeviceID == msg.deviceID && m.logBundleID == msg.bundleID {
			m.teardownAppLogging()
		}
		sel := m.sidebar.SelectedDevice()
		var reloadCmd tea.Cmd
		if sel != nil && sel.ID == msg.deviceID {
			reloadCmd = m.loadAppsCmd(*sel)
		}
		return m, tea.Batch(
			reloadCmd,
			m.setStatus("deleted "+msg.appLabel, ui.StatusOk),
		)

	case deviceTypesMsg:
		if msg.err != nil {
			m.errs = append(m.errs, msg.err)
			if m.createIOSModal != nil {
				m.createIOSModal.SetDeviceTypes(nil)
			}
			return m, m.setStatus("device types: "+errPreview(msg.err), ui.StatusErr)
		}
		if m.createIOSModal != nil {
			m.createIOSModal.SetDeviceTypes(msg.types)
		}
		return m, nil

	case runtimesMsg:
		if msg.err != nil {
			m.errs = append(m.errs, msg.err)
			if m.createIOSModal != nil {
				m.createIOSModal.SetRuntimes(nil)
			}
			return m, m.setStatus("runtimes: "+errPreview(msg.err), ui.StatusErr)
		}
		if m.createIOSModal != nil {
			m.createIOSModal.SetRuntimes(msg.runtimes)
		}
		return m, nil

	case androidSystemImagesMsg:
		if msg.err != nil {
			m.errs = append(m.errs, msg.err)
			if m.createAndModal != nil {
				m.createAndModal.SetSystemImages(nil)
			}
			return m, m.setStatus("system images: "+errPreview(msg.err), ui.StatusErr)
		}
		if m.createAndModal != nil {
			m.createAndModal.SetSystemImages(msg.images)
		}
		return m, nil

	case androidDeviceProfilesMsg:
		if msg.err != nil {
			// Device profiles are optional; log but don't block
			if m.createAndModal != nil {
				m.createAndModal.SetDeviceProfiles(nil)
			}
			return m, nil
		}
		if m.createAndModal != nil {
			m.createAndModal.SetDeviceProfiles(msg.profiles)
		}
		return m, nil

	case createSimulatorResultMsg:
		if msg.err != nil {
			m.errs = append(m.errs, msg.err)
			return m, m.setStatus("create failed: "+errPreview(msg.err), ui.StatusErr)
		}
		m.loading = true
		return m, tea.Batch(
			m.fetchDevicesCmd(),
			m.setStatus("created "+msg.name, ui.StatusOk),
		)

	case createAndroidEmulatorResultMsg:
		if msg.err != nil {
			m.errs = append(m.errs, msg.err)
			return m, m.setStatus("create failed: "+errPreview(msg.err), ui.StatusErr)
		}
		m.loading = true
		return m, tea.Batch(
			m.fetchDevicesCmd(),
			m.setStatus("created "+msg.name, ui.StatusOk),
		)

	case deleteSimulatorResultMsg:
		if msg.err != nil {
			m.errs = append(m.errs, msg.err)
			return m, m.setStatus("delete failed: "+errPreview(msg.err), ui.StatusErr)
		}
		m.loading = true
		return m, tea.Batch(
			m.fetchDevicesCmd(),
			m.setStatus("deleted "+msg.name, ui.StatusOk),
		)

	default:
		// Forward unrecognised messages (e.g. private filepicker readDirMsg) to
		// whichever overlay is active so embedded components can process them.
		if m.uploadPicker != nil {
			updated, cmd := m.uploadPicker.Update(msg)
			m.uploadPicker = &updated
			return m, cmd
		}
		if m.installAppModal != nil {
			updated, cmd := m.installAppModal.Update(msg)
			m.installAppModal = &updated
			return m, cmd
		}
		if m.dbViewerModal != nil {
			updated, cmd := m.dbViewerModal.Update(msg)
			m.dbViewerModal = &updated
			return m, cmd
		}
	}

	return m, nil
}
