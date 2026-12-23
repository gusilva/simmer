package app

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"simmer/internal/device"
	"simmer/internal/ui"
	"simmer/internal/ui/uitest"

	tea "charm.land/bubbletea/v2"
)

const longName = "com.android.adservices.api.something.very.long.package.name.that.keeps.going.on.and.on"

var (
	longDevice = device.Device{ID: "d", Name: "Pixel 9 Pro API 35 with an unusually long AVD name that keeps going",
		Platform: device.PlatformAndroid, Kind: device.KindVirtual, Status: device.StatusRunning, Version: "35"}
	longIOSDevice = device.Device{ID: "i", Name: "iPad Pro 13-inch (M5) with a long simulator name",
		Platform: device.PlatformIOS, Kind: device.KindVirtual, Status: device.StatusOff, Version: "26.2"}
	longApp  = device.App{BundleID: longName, Name: "An App With A Rather Long Display Name That Does Not End", Type: "User"}
	longPath = "/sdcard/Download/" + longName + "/" + longName + ".db"
)

// screenModel is a TUI of the given size with devices and an app loaded.
func screenModel(t *testing.T, w, h int) model {
	t.Helper()
	m := newTestModel()
	for _, msg := range []tea.Msg{
		tea.WindowSizeMsg{Width: w, Height: h},
		discoveryMsg{Devices: []device.Device{longDevice, longIOSDevice}},
		ui.LoadDeviceMsg{Device: longDevice},
		appsListMsg{device: longDevice, apps: []device.App{longApp}},
	} {
		m, _ = step(t, m, msg)
	}
	return m
}

// screens is every screen the TUI can show, filled with data long enough to
// need truncating. An overlay is named after the model field that holds it,
// which TestScreens_CoverEveryOverlay relies on.
func screens(t *testing.T) map[string]func(model) model {
	t.Helper()

	// The pickers read the Mac's filesystem, starting at HOME.
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	for i := range 30 {
		name := filepath.Join(dir, fmt.Sprintf("%02d-%s.apk", i, longName))
		if err := os.WriteFile(name, nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}

	var many []string
	var types []device.DeviceType
	var runtimes []device.Runtime
	var checks []device.HealthCheck
	var fields []device.InfoField
	for i := range 30 {
		name := strconv.Itoa(i) + " " + longName
		many = append(many, name)
		types = append(types, device.DeviceType{Name: name, Identifier: name})
		runtimes = append(runtimes, device.Runtime{Name: name, Identifier: name, IsAvailable: true})
	}
	for i := range 6 {
		checks = append(checks, device.HealthCheck{Section: "Android", Name: many[i],
			Severity: device.SeverityFail, Detail: many[i], Fix: many[i]})
		fields = append(fields, device.InfoField{Key: "UDID", Value: many[i]})
	}
	var folders []device.FileNode
	for _, name := range many {
		folders = append(folders, device.FileNode{Name: name, Path: "/sdcard/" + name, IsDir: true})
	}
	fail := errors.New(strings.Repeat(longName+" ", 3))

	// Listing the directory once keeps the sweep fast.
	install, cmd := ui.NewInstallAppModal(longDevice)
	install, _ = uitest.Settle(install, []tea.Cmd{cmd}, nil)
	upload, cmd := ui.NewUploadPickerModal(longDevice, longPath, dir)
	upload, _ = uitest.Settle(upload, []tea.Cmd{cmd}, nil)

	files := func(m model) model {
		m.mainPane.ShowFilesPanel()
		m.mainPane.SetTree(&device.FileNode{Name: "/", Path: "/", IsDir: true,
			Children: []device.FileNode{{Name: longName, Path: "/" + longName, IsDir: true}}})
		return m
	}

	return map[string]func(model) model{
		"apps":  func(m model) model { return m },
		"files": files,
		"search": func(m model) model {
			m = files(m)
			m.mainPane.SetFileSearchResults(longName, []device.FileMatch{{Name: longName, Path: longPath, Size: 1 << 20}})
			return m
		},

		"dbViewerModal": func(m model) model {
			m, _ = step(t, m, ui.ShowSQLiteViewerMsg{Device: longDevice, DBPath: longPath, DBName: longName + ".db"})
			return m
		},
		"helpOverlay": func(m model) model {
			v := m.contextHelpOverlay()
			m.helpOverlay = &v
			return m
		},
		"infoOverlay": func(m model) model {
			v := ui.NewInfoOverlay(longDevice, device.DeviceInfo{Fields: fields}, m.width, m.height)
			m.infoOverlay = &v
			return m
		},
		"doctorOverlay": func(m model) model {
			v := ui.NewDoctorOverlay(m.width, m.height)
			v.SetChecks(checks)
			m.doctorOverlay = &v
			return m
		},
		"platformPicker": func(m model) model {
			v := ui.NewPlatformPickerModal()
			m.platformPicker = &v
			return m
		},
		"createIOSModal": func(m model) model {
			v, _ := ui.NewCreateSimulatorModal()
			v.SetDeviceTypes(types)
			v.SetRuntimes(runtimes)
			m.createIOSModal = &v
			return m
		},
		"createAndModal": func(m model) model {
			v, _ := ui.NewCreateAndroidEmulatorModal()
			v.SetSystemImages(runtimes)
			v.SetDeviceProfiles(types)
			m.createAndModal = &v
			return m
		},
		"deleteAlert": func(m model) model {
			v := ui.NewDeleteSimulatorAlert(longDevice)
			m.deleteAlert = &v
			return m
		},
		"deleteAppAlert": func(m model) model {
			v := ui.NewDeleteAppAlert(longDevice, longApp)
			m.deleteAppAlert = &v
			return m
		},
		"closeAppAlert": func(m model) model {
			v := ui.NewCloseAppAlert(longDevice, longApp)
			m.closeAppAlert = &v
			return m
		},
		"installAppModal": func(m model) model {
			v := install
			m.installAppModal = &v
			return m
		},
		"installAppModal rebuild": func(m model) model {
			v := install
			v.SetRebuildApp(device.App{BundleID: longName, Name: strings.Repeat(longName, 3)})
			m.installAppModal = &v
			return m
		},
		"installAppModal schemes": func(m model) model {
			v := ui.NewInstallAppModalAtScheme(longIOSDevice, longPath, many)
			m.installAppModal = &v
			return m
		},
		"installAppModal error": func(m model) model {
			v := ui.NewInstallAppModalAtScheme(longIOSDevice, longPath, nil)
			v.SetSchemesError(fail.Error())
			m.installAppModal = &v
			return m
		},
		"uploadFolder": func(m model) model {
			v, _ := ui.NewUploadFolderModal(longDevice, "/sdcard/Download")
			v.SetListing("/sdcard/Download", folders, nil)
			m.uploadFolder = &v
			return m
		},
		"uploadFolder error": func(m model) model {
			v, _ := ui.NewUploadFolderModal(longDevice, "/sdcard/Download")
			v.SetListing("/sdcard/Download", nil, fail)
			m.uploadFolder = &v
			return m
		},
		"uploadPicker": func(m model) model {
			v := upload
			m.uploadPicker = &v
			return m
		},
		"replaceAlert": func(m model) model {
			v := ui.NewReplaceFileAlert(longDevice, longPath)
			m.replaceAlert = &v
			return m
		},
		"actionMenu": func(m model) model {
			v := ui.NewActionMenuModal(longApp.Name, []ui.ActionMenuItem{{Label: "Launch"}, {Label: longName}})
			m.actionMenu = &v
			return m
		},
		"rnOptionsModal": func(m model) model {
			v := ui.NewRNOptionsModal(longDevice, longApp, true, true)
			m.rnOptionsModal = &v
			return m
		},
		"textPromptModal": func(m model) model {
			v, _ := ui.NewTextPromptModal(ui.TextPromptKind(0), "Configure "+longApp.Name, longName, longName, longDevice, longApp, nil)
			m.textPromptModal = &v
			return m
		},
	}
}

// A new overlay joins the layout sweep: every overlay the model can hold must
// have a screen.
func TestScreens_CoverEveryOverlay(t *testing.T) {
	all := screens(t)
	typ := reflect.TypeFor[model]()
	for i := range typ.NumField() {
		f := typ.Field(i)
		if f.Type.Kind() != reflect.Pointer || !strings.HasPrefix(f.Type.Elem().PkgPath(), "simmer/internal/ui") {
			continue
		}
		if all[f.Name] == nil {
			t.Errorf("no screen named %q in screens()", f.Name)
		}
	}
}
