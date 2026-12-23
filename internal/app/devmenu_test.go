package app

import (
	"context"
	"errors"
	"testing"

	tea "charm.land/bubbletea/v2"

	"simmer/internal/device"
	"simmer/internal/ui"
	"simmer/internal/ui/uitest"
)

// devMenuManager stands in for one platform's manager: it accepts a dev menu
// trigger, or fails it with err.
type devMenuManager struct {
	platform device.Platform
	kind     device.DeviceKind
	err      error
}

func (f devMenuManager) ListDevices(context.Context) ([]device.Device, error) { return nil, nil }
func (f devMenuManager) Platform() device.Platform                            { return f.platform }
func (f devMenuManager) Kind() device.DeviceKind                              { return f.kind }
func (f devMenuManager) TriggerDevMenu(context.Context, string, string) error { return f.err }

// settledModel lets uitest.Settle drive the root model, whose Update returns
// tea.Model.
type settledModel struct{ model }

func (s settledModel) Update(msg tea.Msg) (settledModel, tea.Cmd) {
	res, cmd := s.model.Update(msg)
	return settledModel{res.(model)}, cmd
}

// A simulator accepts a shake whether or not the app has a dev menu to open, so
// its status must not claim that one opened.
func TestDevMenuStatus(t *testing.T) {
	tests := []struct {
		name     string
		manager  devMenuManager
		want     string
		wantKind ui.StatusKind
	}{
		{
			name:     "ios simulator",
			manager:  devMenuManager{platform: device.PlatformIOS, kind: device.KindVirtual},
			want:     "Shake sent (the menu only opens in debug builds)",
			wantKind: ui.StatusInfo,
		},
		{
			name:     "physical ios",
			manager:  devMenuManager{platform: device.PlatformIOS, kind: device.KindPhysical},
			want:     "Dev menu triggered",
			wantKind: ui.StatusOk,
		},
		{
			name:     "android emulator",
			manager:  devMenuManager{platform: device.PlatformAndroid, kind: device.KindVirtual},
			want:     "Dev menu triggered",
			wantKind: ui.StatusOk,
		},
		{
			name: "ios simulator refuses the shake",
			manager: devMenuManager{
				platform: device.PlatformIOS, kind: device.KindVirtual,
				err: errors.New("device is not booted"),
			},
			want:     "dev menu trigger failed: device is not booted",
			wantKind: ui.StatusErr,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := newTestModel()
			m.coordinator = device.NewCoordinator(tt.manager)
			selected := ui.RNOptionSelectedMsg{
				Option: ui.RNOptionDevMenu,
				Device: device.Device{ID: "1", Platform: tt.manager.platform, Kind: tt.manager.kind},
				App:    device.App{BundleID: "com.example.app", IsReactNative: true},
			}

			got, _ := uitest.Settle(settledModel{m}, []tea.Cmd{func() tea.Msg { return selected }}, nil)

			if got.status != tt.want || got.statusKind != tt.wantKind {
				t.Errorf("status = %q (kind %d), want %q (kind %d)", got.status, got.statusKind, tt.want, tt.wantKind)
			}
		})
	}
}
