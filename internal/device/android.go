package device

import (
	"bufio"
	"context"
	"encoding/base64"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"syscall"

	"github.com/electricbubble/gadb"

	"simmer/internal/logging"
)

type androidManager struct {
	logger *logging.Logger
}

// rnDetectCache memoizes React Native detection results keyed by
// "bundleID@nativeLibDir" (the dir path changes on reinstall/update,
// naturally invalidating the entry). Shared across the emulator and physical
// Android managers since the check and its cost are identical for both.
var rnDetectCache sync.Map // map[string]bool

// NewAndroidManager returns a Manager implementation for Android emulators.
func NewAndroidManager(logger *logging.Logger) Manager {
	return &androidManager{logger: logger}
}

// Platform reports the platform this manager handles.
func (m *androidManager) Platform() Platform { return PlatformAndroid }

// Kind marks this manager as handling virtual devices (emulators only).
func (m *androidManager) Kind() DeviceKind { return KindVirtual }

// Boot launches the emulator in its own OS session, so terminal hangups and
// signals to Simmer's process group cannot shut it down. Starting it without
// waiting alone does not provide that isolation. The context is intentionally
// not forwarded: returning from Boot or timing out must not kill the emulator.
func (m *androidManager) Boot(_ context.Context, id string) error {
	args := []string{"-avd", id}
	cmd := exec.Command("emulator", args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	// Nil stdio connects to /dev/null rather than the TUI's terminal.
	err := cmd.Start()
	m.logger.LogStart("emulator", args, err)
	if err != nil {
		return fmt.Errorf("emulator -avd %s: %w", id, err)
	}

	go func() { _ = cmd.Wait() }()
	return nil
}

// Shutdown sends a kill command to the running emulator whose AVD name matches
// id. It maps the AVD name back to an adb serial via `adb -s <serial> emu avd
// name`, then issues `adb -s <serial> emu kill`.
func (m *androidManager) Shutdown(ctx context.Context, id string) error {
	serial, err := resolveAndroidSerial(ctx, id)
	if err != nil {
		return err
	}

	cmd := exec.CommandContext(ctx, "adb", "-s", serial, "emu", "kill")
	out, err := cmd.CombinedOutput()
	m.logger.LogExec("adb", []string{"-s", serial, "emu", "kill"}, string(out), err)
	if err != nil {
		msg := strings.TrimSpace(string(out))
		if msg == "" {
			return fmt.Errorf("adb -s %s emu kill: %w", serial, err)
		}

		return fmt.Errorf("adb -s %s emu kill: %w: %s", serial, err, msg)
	}

	return nil
}

// gadbDevice returns a gadb Device for the given adb serial.
// It iterates DeviceList() since gadb.Device has unexported fields and cannot
// be constructed directly.
func gadbDevice(serial string) (gadb.Device, error) {
	client, err := gadb.NewClient()
	if err != nil {
		return gadb.Device{}, fmt.Errorf("adb server unavailable: %w", err)
	}
	devices, err := client.DeviceList()
	if err != nil {
		return gadb.Device{}, fmt.Errorf("list devices: %w", err)
	}
	for _, d := range devices {
		if d.Serial() == serial {
			return d, nil
		}
	}
	return gadb.Device{}, fmt.Errorf("device %s not found or offline", serial)
}

// resolveAndroidSerial returns the adb serial for an Android device id,
// which is the serial itself for physical hardware and an AVD name for an
// emulator (resolved by asking each running emulator its name).
//
// Both forms have to work here: every Android capability — app lists,
// file trees, SQLite queries — reaches the device through this, so an
// emulator-only lookup silently excluded physical devices from all of them.
//
// Uses gadb to list devices so no `adb devices` subprocess is spawned; the
// emu console command still needs a subprocess since gadb does not implement
// the emulator protocol.
func resolveAndroidSerial(ctx context.Context, deviceID string) (string, error) {
	client, err := gadb.NewClient()
	if err != nil {
		return "", fmt.Errorf("adb server unavailable: %w", err)
	}
	serials, err := client.DeviceSerialList()
	if err != nil {
		return "", fmt.Errorf("adb list devices: %w", err)
	}

	// A physical device is identified by its serial already. An emulator is
	// identified by its AVD name, which is never a connected serial, so an
	// exact match here cannot shadow the lookup below.
	for _, serial := range serials {
		if serial == deviceID {
			return serial, nil
		}
	}

	for _, serial := range serials {
		if !strings.HasPrefix(serial, "emulator-") {
			continue
		}
		nameOut, err := exec.CommandContext(ctx, "adb", "-s", serial, "emu", "avd", "name").Output()
		if err != nil {
			continue
		}
		// Output is "<name>\nOK\n" — take first line only.
		firstLine := strings.TrimSpace(strings.SplitN(string(nameOut), "\n", 2)[0])
		if firstLine == deviceID {
			return serial, nil
		}
	}
	return "", fmt.Errorf("no connected device or running emulator matches %q", deviceID)
}

// ToolVersion returns the adb version string (e.g. "1.0.41").
func (m *androidManager) ToolVersion(ctx context.Context) (Platform, string) {
	ok, v := adbVersion(ctx)
	if !ok {
		return PlatformAndroid, "n/a"
	}
	return PlatformAndroid, v
}

// AdbServer reports whether the adb server is listening, so a discovery
// that finds no Android devices can say whether there are none or whether
// they could not be asked.
func (m *androidManager) AdbServer(_ context.Context) AdbServerState {
	return ProbeAdbServer()
}

// adbVersion reads `adb version`, whose first line is "Android Debug Bridge
// version 1.0.41". It does not need the server, so it says nothing about
// whether the server is running.
func adbVersion(ctx context.Context) (bool, string) {
	out, err := exec.CommandContext(ctx, "adb", "version").Output()
	if err != nil {
		return false, ""
	}

	line := strings.SplitN(string(out), "\n", 2)[0]
	const prefix = "Android Debug Bridge version "

	return true, strings.TrimPrefix(strings.TrimSpace(line), prefix)
}

func (m *androidManager) Create(ctx context.Context, name, deviceProfileID, systemImagePkg string) (string, error) {
	args := []string{"create", "avd", "--name", name, "--package", systemImagePkg, "--force"}
	if deviceProfileID != "" {
		args = append(args, "--device", deviceProfileID)
	}
	cmd := exec.CommandContext(ctx, "avdmanager", args...)
	// avdmanager may prompt "Do you wish to create a custom hardware profile?"
	cmd.Stdin = strings.NewReader("no\n")
	out, err := cmd.CombinedOutput()
	m.logger.LogExec("avdmanager", args, string(out), err)
	if err != nil {
		msg := strings.TrimSpace(string(out))
		if msg == "" {
			return "", fmt.Errorf("avdmanager create avd: %w", err)
		}
		return "", fmt.Errorf("avdmanager create avd: %w: %s", err, msg)
	}
	return name, nil
}

func (m *androidManager) Delete(ctx context.Context, id string) error {
	cmd := exec.CommandContext(ctx, "avdmanager", "delete", "avd", "--name", id)
	out, err := cmd.CombinedOutput()
	m.logger.LogExec("avdmanager", []string{"delete", "avd", "--name", id}, string(out), err)
	if err != nil {
		msg := strings.TrimSpace(string(out))
		if msg == "" {
			return fmt.Errorf("avdmanager delete avd %s: %w", id, err)
		}
		return fmt.Errorf("avdmanager delete avd %s: %w: %s", id, err, msg)
	}
	return nil
}

// InstallApp installs an APK (or builds one via gradle) onto an Android emulator.
// If path ends with .apk it is installed directly; otherwise path is treated as
// a gradle project root, where `./gradlew assembleDebug` is run first.
func (m *androidManager) InstallApp(ctx context.Context, deviceID, path, _ string) error {
	p := expandPath(path)
	serial, err := resolveAndroidSerial(ctx, deviceID)
	if err != nil {
		return fmt.Errorf("find android serial: %w", err)
	}
	apkPath := p
	if !strings.HasSuffix(strings.ToLower(p), ".apk") {
		apkPath, err = gradleBuild(ctx, m.logger, p)
		if err != nil {
			return err
		}
	}
	return adbInstall(ctx, m.logger, serial, apkPath)
}

func adbInstall(ctx context.Context, logger *logging.Logger, serial, apkPath string) error {
	cmd := exec.CommandContext(ctx, "adb", "-s", serial, "install", "-r", apkPath)
	out, err := cmd.CombinedOutput()
	logger.LogExec("adb", []string{"-s", serial, "install", "-r", apkPath}, string(out), err)
	if err != nil {
		msg := strings.TrimSpace(string(out))
		if msg == "" {
			return fmt.Errorf("adb install: %w", err)
		}
		return fmt.Errorf("adb install: %w: %s", err, msg)
	}
	return nil
}

func gradleBuild(ctx context.Context, logger *logging.Logger, projectDir string) (string, error) {
	info, err := os.Stat(projectDir)
	if err != nil {
		return "", fmt.Errorf("project path %q: %w", projectDir, err)
	}
	if !info.IsDir() {
		return "", fmt.Errorf("%q is not a directory", projectDir)
	}

	gradlew := filepath.Join(projectDir, "gradlew")
	if _, err := os.Stat(gradlew); err != nil {
		return "", fmt.Errorf("gradlew not found in %s (not a gradle project?)", projectDir)
	}

	cmd := exec.CommandContext(ctx, gradlew, "assembleDebug")
	cmd.Dir = projectDir
	out, err := cmd.CombinedOutput()
	logger.LogExec(gradlew, []string{"assembleDebug"}, string(out), err)
	if err != nil {
		msg := strings.TrimSpace(string(out))
		return "", fmt.Errorf("gradle assembleDebug: %w: %s", err, msg)
	}

	apk, err := findAPKInOutputs(projectDir)
	if err != nil {
		return "", fmt.Errorf("build succeeded but %w", err)
	}
	return apk, nil
}

func findAPKInOutputs(projectDir string) (string, error) {
	outputsDir := filepath.Join(projectDir, "app", "build", "outputs", "apk")
	var found string
	err := filepath.Walk(outputsDir, func(path string, info os.FileInfo, err error) error {
		if err != nil || found != "" {
			return err
		}
		if !info.IsDir() && strings.HasSuffix(strings.ToLower(path), ".apk") {
			found = path
		}
		return nil
	})
	if err != nil && found == "" {
		return "", fmt.Errorf("no APK found in %s", outputsDir)
	}
	if found == "" {
		return "", fmt.Errorf("no APK found in %s", outputsDir)
	}
	return found, nil
}

// TerminateApp stops a running app via `adb shell am force-stop`. Best-effort:
// callers typically ignore the error since the app may not be running.
func (m *androidManager) TerminateApp(ctx context.Context, deviceID, bundleID string) error {
	serial, err := resolveAndroidSerial(ctx, deviceID)
	if err != nil {
		return fmt.Errorf("find android serial: %w", err)
	}
	d, err := gadbDevice(serial)
	if err != nil {
		return err
	}
	out, err := d.RunShellCommand("am", "force-stop", bundleID)
	m.logger.LogExec("adb shell", []string{"am", "force-stop", bundleID}, out, err)
	return err
}

// LaunchApp starts an already-installed app. device.App only stores the
// package name (BundleID), not an activity, so the launcher activity is
// resolved first via `cmd package resolve-activity`.
func (m *androidManager) LaunchApp(ctx context.Context, deviceID, bundleID string) error {
	serial, err := resolveAndroidSerial(ctx, deviceID)
	if err != nil {
		return fmt.Errorf("find android serial: %w", err)
	}
	d, err := gadbDevice(serial)
	if err != nil {
		return err
	}
	activity, err := androidResolveLauncherActivity(d, bundleID)
	if err != nil {
		return fmt.Errorf("resolve launcher activity: %w", err)
	}
	component := bundleID + "/" + activity
	out, err := d.RunShellCommand("am", "start", "-n", component)
	m.logger.LogExec("adb shell", []string{"am", "start", "-n", component}, out, err)
	return err
}

// SetBundlerLocation patches the app's default SharedPreferences with the
// debug_http_host key React Native reads for the Metro bundler address, then
// force-stops and relaunches the app so it picks up the change.
func (m *androidManager) SetBundlerLocation(ctx context.Context, deviceID, bundleID, hostPort string) error {
	serial, err := resolveAndroidSerial(ctx, deviceID)
	if err != nil {
		return fmt.Errorf("find android serial: %w", err)
	}
	d, err := gadbDevice(serial)
	if err != nil {
		return err
	}
	if err := androidWriteDebugHost(m.logger, d, bundleID, hostPort); err != nil {
		return err
	}
	out, err := d.RunShellCommand("am", "force-stop", bundleID)
	m.logger.LogExec("adb shell", []string{"am", "force-stop", bundleID}, out, err)
	return m.LaunchApp(ctx, deviceID, bundleID)
}

// TriggerDevMenu opens the React Native dev menu via the hardware Menu key
// (KEYCODE_MENU), the standard emulator/device dev-menu shortcut.
func (m *androidManager) TriggerDevMenu(ctx context.Context, deviceID, _ string) error {
	serial, err := resolveAndroidSerial(ctx, deviceID)
	if err != nil {
		return fmt.Errorf("find android serial: %w", err)
	}
	d, err := gadbDevice(serial)
	if err != nil {
		return err
	}
	out, err := d.RunShellCommand("input", "keyevent", "82")
	m.logger.LogExec("adb shell", []string{"input", "keyevent", "82"}, out, err)
	return err
}

// androidWriteDebugHost patches pkg's default SharedPreferences file
// (shared_prefs/<pkg>_preferences.xml) with debug_http_host=hostPort via
// `adb shell run-as`, which requires the app be debuggable. The file content
// is base64-encoded on the wire so hostPort never appears unescaped inside a
// shell command string.
func androidWriteDebugHost(logger *logging.Logger, d gadb.Device, pkg, hostPort string) error {
	prefsDir := fmt.Sprintf("/data/data/%s/shared_prefs", pkg)
	prefsPath := fmt.Sprintf("%s/%s_preferences.xml", prefsDir, pkg)

	existing, _ := d.RunShellCommand("run-as", pkg, "cat", prefsPath)
	patched := patchDebugHostXML(existing, hostPort)
	encoded := base64.StdEncoding.EncodeToString([]byte(patched))

	script := fmt.Sprintf("mkdir -p %s && echo %s | base64 -d > %s", prefsDir, encoded, prefsPath)
	out, err := d.RunShellCommand("run-as", pkg, "sh", "-c", "'"+script+"'")
	logger.LogExec("adb shell", []string{"run-as", pkg, "sh", "-c", "<write debug_http_host>"}, out, err)
	if err != nil {
		return fmt.Errorf("run-as write shared_prefs: %w: %s", err, strings.TrimSpace(out))
	}
	return nil
}

// debugHostEntryRE matches an existing debug_http_host string entry inside a
// SharedPreferences XML document, for patchDebugHostXML.
var debugHostEntryRE = regexp.MustCompile(`<string name="debug_http_host">[^<]*</string>`)

// patchDebugHostXML sets (inserting or replacing) the debug_http_host entry
// in a SharedPreferences XML document, the key React Native's
// PackagerConnectionSettings reads for the Metro bundler host:port. existing
// may be empty — the app may not have a preferences file yet on first run —
// in which case a minimal valid document is generated.
func patchDebugHostXML(existing, hostPort string) string {
	entry := `<string name="debug_http_host">` + escapeXMLText(hostPort) + `</string>`

	existing = strings.TrimSpace(existing)
	if existing == "" || !strings.Contains(existing, "<map>") {
		return "<?xml version='1.0' encoding='utf-8' standalone='yes' ?>\n<map>\n" + entry + "\n</map>\n"
	}
	if debugHostEntryRE.MatchString(existing) {
		return debugHostEntryRE.ReplaceAllString(existing, entry)
	}
	return strings.Replace(existing, "</map>", entry+"\n</map>", 1)
}

func escapeXMLText(s string) string {
	var b strings.Builder
	if err := xml.EscapeText(&b, []byte(s)); err != nil {
		return s
	}
	return b.String()
}

// androidResolveLauncherActivity looks up the launcher activity for a package
// via `cmd package resolve-activity --brief`, whose last line is
// "<package>/<activity>".
func androidResolveLauncherActivity(d gadb.Device, bundleID string) (string, error) {
	out, err := d.RunShellCommand("cmd", "package", "resolve-activity", "--brief", bundleID)
	if err != nil {
		return "", err
	}
	return parseLauncherActivity(out, bundleID)
}

// parseLauncherActivity extracts "<activity>" from `cmd package
// resolve-activity --brief` output, whose relevant line is
// "<package>/<activity>".
func parseLauncherActivity(out, bundleID string) (string, error) {
	prefix := bundleID + "/"
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if activity, ok := strings.CutPrefix(line, prefix); ok && activity != "" {
			return activity, nil
		}
	}
	return "", fmt.Errorf("no launcher activity found for %s", bundleID)
}

// DeleteApp uninstalls an app from an Android emulator via pm uninstall.
func (m *androidManager) DeleteApp(ctx context.Context, deviceID, bundleID string) error {
	serial, err := resolveAndroidSerial(ctx, deviceID)
	if err != nil {
		return fmt.Errorf("find android serial: %w", err)
	}
	d, err := gadbDevice(serial)
	if err != nil {
		return err
	}
	out, err := d.RunShellCommand("pm", "uninstall", bundleID)
	m.logger.LogExec("adb shell", []string{"pm", "uninstall", bundleID}, out, err)
	if err != nil {
		return fmt.Errorf("pm uninstall %s: %w", bundleID, err)
	}
	if strings.Contains(out, "Failure") {
		return fmt.Errorf("pm uninstall %s: %s", bundleID, strings.TrimSpace(out))
	}
	return nil
}

// StartInstall runs build → install → launch in a background goroutine and
// streams progress events. The pipeline runs entirely outside the caller's
// context; call BuildStream.Stop to cancel it.
func (m *androidManager) StartInstall(dev Device, path, _ string) (*BuildStream, error) {
	events := make(chan string, 64)
	done := make(chan error, 1)
	ctx, cancel := newBuildContext()

	go func() {
		defer close(events)
		defer cancel()

		p := expandPath(path)

		serial, err := resolveAndroidSerial(ctx, dev.ID)
		if err != nil {
			done <- fmt.Errorf("find android serial: %w", err)
			return
		}

		apkPath := p
		if !strings.HasSuffix(strings.ToLower(p), ".apk") {
			sendEvent(ctx, events, "Building…")
			apkPath, err = gradleBuildStream(ctx, m.logger, events, p)
			if err != nil {
				done <- err
				return
			}
		}

		sendEvent(ctx, events, "Installing…")
		if err := adbInstall(ctx, m.logger, serial, apkPath); err != nil {
			done <- err
			return
		}

		pkg, err := apkPackageName(ctx, apkPath)
		if err != nil {
			done <- nil
			return
		}

		sendEvent(ctx, events, "Launching…")
		if d, err := gadbDevice(serial); err == nil {
			_, _ = d.RunShellCommand("monkey", "-p", pkg, "-c", "android.intent.category.LAUNCHER", "1")
		}
		done <- nil
	}()

	return &BuildStream{Events: events, Done: done, Stop: cancel}, nil
}

// gradleBuildStream runs ./gradlew assembleDebug and forwards filtered lines to events.
func gradleBuildStream(ctx context.Context, logger *logging.Logger, events chan<- string, projectDir string) (string, error) {
	info, err := os.Stat(projectDir)
	if err != nil {
		return "", fmt.Errorf("project path %q: %w", projectDir, err)
	}
	if !info.IsDir() {
		return "", fmt.Errorf("%q is not a directory", projectDir)
	}

	gradlew := filepath.Join(projectDir, "gradlew")
	if _, err := os.Stat(gradlew); err != nil {
		return "", fmt.Errorf("gradlew not found in %s", projectDir)
	}

	cmd := exec.CommandContext(ctx, gradlew, "assembleDebug")
	cmd.Dir = projectDir

	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return "", fmt.Errorf("gradle stdout pipe: %w", err)
	}
	var stderrBuf strings.Builder
	cmd.Stderr = &stderrBuf

	if err := cmd.Start(); err != nil {
		logger.LogStart(gradlew, []string{"assembleDebug"}, err)
		return "", fmt.Errorf("gradle start: %w", err)
	}
	logger.LogStart(gradlew, []string{"assembleDebug"}, nil)

	scanner := bufio.NewScanner(stdout)
	for scanner.Scan() {
		if line := filterGradleLine(scanner.Text()); line != "" {
			sendEvent(ctx, events, line)
		}
	}

	if err := cmd.Wait(); err != nil {
		logger.LogExec(gradlew, []string{"assembleDebug"}, stderrBuf.String(), err)
		msg := strings.TrimSpace(stderrBuf.String())
		if msg == "" {
			return "", fmt.Errorf("gradle assembleDebug: %w", err)
		}
		return "", fmt.Errorf("gradle assembleDebug: %w: %s", err, msg)
	}

	apk, err := findAPKInOutputs(projectDir)
	if err != nil {
		return "", fmt.Errorf("build succeeded but %w", err)
	}
	return apk, nil
}

// filterGradleLine returns a short summary for interesting gradle lines, or "".
func filterGradleLine(line string) string {
	line = strings.TrimSpace(line)
	switch {
	case strings.HasPrefix(line, "> Task "):
		return line[len("> Task "):]
	case strings.HasPrefix(line, "BUILD SUCCESSFUL"):
		return "Build succeeded"
	case strings.Contains(line, "FAILED") || strings.Contains(line, "error:"):
		return line
	}
	return ""
}

// apkPackageName extracts the package name from an APK via `aapt dump badging`.
func apkPackageName(ctx context.Context, apkPath string) (string, error) {
	out, err := exec.CommandContext(ctx, "aapt", "dump", "badging", apkPath).Output()
	if err != nil {
		return "", fmt.Errorf("aapt dump badging: %w", err)
	}
	for _, line := range strings.Split(string(out), "\n") {
		if !strings.HasPrefix(line, "package:") {
			continue
		}
		for _, field := range strings.Fields(line) {
			if strings.HasPrefix(field, "name='") {
				pkg := strings.TrimPrefix(field, "name='")
				pkg = strings.TrimSuffix(pkg, "'")
				return pkg, nil
			}
		}
	}
	return "", fmt.Errorf("package name not found in aapt output")
}

// ListDeviceTypes returns Android device profiles via `avdmanager list device`.
func (m *androidManager) ListDeviceTypes(ctx context.Context) ([]DeviceType, error) {
	out, err := exec.CommandContext(ctx, "avdmanager", "list", "device").Output()
	m.logger.LogExec("avdmanager", []string{"list", "device"}, string(out), err)
	if err != nil {
		return nil, fmt.Errorf("avdmanager list device: %w", err)
	}
	return parseAVDManagerDevices(out), nil
}

// ListRuntimes returns installed Android system images by scanning the SDK directory.
func (m *androidManager) ListRuntimes(ctx context.Context) ([]Runtime, error) {
	sdkPath := androidSDKPath()
	if sdkPath == "" {
		return nil, errNoAndroidSDK
	}
	sysImagesDir := filepath.Join(sdkPath, "system-images")
	apiEntries, err := os.ReadDir(sysImagesDir)
	if err != nil {
		return nil, fmt.Errorf("read system-images dir: %w", err)
	}

	var runtimes []Runtime
	for _, apiEntry := range apiEntries {
		if !apiEntry.IsDir() || !strings.HasPrefix(apiEntry.Name(), "android-") {
			continue
		}
		apiStr := strings.TrimPrefix(apiEntry.Name(), "android-")
		tagEntries, err := os.ReadDir(filepath.Join(sysImagesDir, apiEntry.Name()))
		if err != nil {
			continue
		}
		for _, tagEntry := range tagEntries {
			if !tagEntry.IsDir() {
				continue
			}
			tag := tagEntry.Name()
			abiEntries, err := os.ReadDir(filepath.Join(sysImagesDir, apiEntry.Name(), tag))
			if err != nil {
				continue
			}
			for _, abiEntry := range abiEntries {
				if !abiEntry.IsDir() {
					continue
				}
				abi := abiEntry.Name()
				pkg := fmt.Sprintf("system-images;android-%s;%s;%s", apiStr, tag, abi)
				name := fmt.Sprintf("API %s  %s  %s", apiStr, tag, abi)
				runtimes = append(runtimes, Runtime{
					Name:        name,
					Identifier:  pkg,
					Version:     apiStr,
					IsAvailable: true,
				})
			}
		}
	}

	if len(runtimes) == 0 {
		return nil, fmt.Errorf("no system images found in %s", sysImagesDir)
	}
	return runtimes, nil
}

// errNoAndroidSDK reads as a clause so it composes when wrapped, which is
// why it does not open with the product name.
var errNoAndroidSDK = errors.New("no Android SDK found; set ANDROID_HOME or ANDROID_SDK_ROOT")

func androidSDKPath() string {
	if p := os.Getenv("ANDROID_HOME"); p != "" {
		return p
	}
	if p := os.Getenv("ANDROID_SDK_ROOT"); p != "" {
		return p
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, "Library", "Android", "sdk")
}

func parseAVDManagerDevices(out []byte) []DeviceType {
	var devices []DeviceType
	var curID, curName string
	for line := range strings.SplitSeq(string(out), "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "id:") {
			if i := strings.Index(line, `"`); i >= 0 {
				if j := strings.LastIndex(line, `"`); j > i {
					curID = line[i+1 : j]
				}
			}
			curName = ""
		} else if after, ok := strings.CutPrefix(line, "Name:"); ok {
			curName = strings.TrimSpace(after)
		} else if line == "---------" || line == "" {
			if curID != "" && curName != "" {
				devices = append(devices, DeviceType{Name: curName, Identifier: curID})
			}
			curID, curName = "", ""
		}
	}
	if curID != "" && curName != "" {
		devices = append(devices, DeviceType{Name: curName, Identifier: curID})
	}
	return devices
}

func avdAPILevel(avdName string) string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}

	path := filepath.Join(home, ".android", "avd", avdName+".ini")
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer func() { _ = f.Close() }()

	s := bufio.NewScanner(f)
	for s.Scan() {
		k, v, ok := strings.Cut(s.Text(), "=")
		if !ok {
			continue
		}

		if strings.TrimSpace(k) == "target" {
			return strings.TrimPrefix(strings.TrimSpace(v), "android-")
		}
	}

	return ""
}

func (m *androidManager) ListDevices(ctx context.Context) ([]Device, error) {
	// 1. Get defined emulators
	avds, err := m.getAVDs(ctx)
	if err != nil {
		return nil, err
	}

	// 2. Get running devices via adb, keyed by AVD name
	// Without the adb server nothing can say which AVDs are running, and
	// reporting them all as off would be a false statement about the ones
	// that are.
	running, err := m.getRunningDevices(ctx)
	reachable := err == nil

	var devices []Device
	for _, name := range avds {
		status := StatusOff
		serial, isRunning := running[name]
		switch {
		case !reachable:
			status = StatusUnknown
		case isRunning:
			status = StatusRunning
		}

		devices = append(devices, Device{
			ID:       name,
			Name:     name,
			Platform: PlatformAndroid,
			Version:  avdAPILevel(name), // AVD list doesn't easily give version without more commands
			Status:   status,
			Serial:   serial,
		})
	}

	return devices, nil
}

func (m *androidManager) getAVDs(ctx context.Context) ([]string, error) {
	cmd := exec.CommandContext(ctx, "emulator", "-list-avds")
	output, err := cmd.Output()
	m.logger.LogExec("emulator", []string{"-list-avds"}, string(output), err)
	if err != nil {
		return nil, fmt.Errorf("failed to run emulator -list-avds: %w", err)
	}

	return parseAVDs(output), nil
}

func parseAVDs(output []byte) []string {
	lines := strings.Split(strings.TrimSpace(string(output)), "\n")
	var avds []string
	for _, line := range lines {
		if trimmed := strings.TrimSpace(line); trimmed != "" {
			avds = append(avds, trimmed)
		}
	}
	return avds
}

// getRunningDevices returns the adb serial of every running emulator, keyed
// by the AVD name it reports. The serial is kept, not just the fact that the
// AVD is running: it is the name `adb devices` shows, so a user or a script
// will reasonably use it to refer to the device.
func (m *androidManager) getRunningDevices(ctx context.Context) (map[string]string, error) {
	client, err := gadb.NewClient()
	if err != nil {
		return nil, fmt.Errorf("adb server unavailable: %w", err)
	}
	serials, err := client.DeviceSerialList()
	if err != nil {
		return nil, fmt.Errorf("adb list devices: %w", err)
	}

	running := make(map[string]string)
	for _, serial := range serials {
		if !strings.HasPrefix(serial, "emulator-") {
			continue
		}
		nameOut, err := exec.CommandContext(ctx, "adb", "-s", serial, "emu", "avd", "name").Output()
		if err == nil {
			// Output is "<name>\nOK\n" — take first line only.
			firstLine := strings.TrimSpace(strings.SplitN(string(nameOut), "\n", 2)[0])
			if firstLine != "" {
				running[firstLine] = serial
				continue
			}
		}
		running[serial] = serial
	}
	return running, nil
}

// ListApps implements AppLister for Android emulators. It fetches
// user-installed packages via `pm list packages -3 -f` and returns
// immediately — version names and React Native status are fetched
// separately (FetchAppVersions, DetectReactNative) so this call is a single
// adb round-trip.
func (m *androidManager) ListApps(ctx context.Context, id string) ([]App, error) {
	serial, err := resolveAndroidSerial(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("find serial for %s: %w", id, err)
	}

	d, err := gadbDevice(serial)
	if err != nil {
		return nil, err
	}
	pkgOut, err := d.RunShellCommand("pm", "list", "packages", "-3", "-f")
	m.logger.LogExec("adb shell", []string{"pm", "list", "packages", "-3", "-f"}, pkgOut, err)
	if err != nil {
		return nil, fmt.Errorf("pm list packages -3 -f: %w", err)
	}

	type entry struct{ path string }
	byID := map[string]entry{}

	for line := range strings.SplitSeq(strings.TrimSpace(string(pkgOut)), "\n") {
		line = strings.TrimSpace(line)
		after, ok := strings.CutPrefix(line, "package:")
		if !ok {
			continue
		}
		// format: /data/app/~~xxx/com.example.app-1/base.apk=com.example.app
		eq := strings.LastIndex(after, "=")
		if eq < 0 {
			continue
		}
		// Clone breaks the reference to the large pkgOut backing array so it
		// can be GC'd once this function returns.
		bundleID := strings.Clone(strings.TrimSpace(after[eq+1:]))
		path := strings.Clone(after[:eq])
		if bundleID != "" {
			byID[bundleID] = entry{path: path}
		}
	}

	if len(byID) == 0 {
		return nil, nil
	}

	// Version names are fetched separately via FetchAppVersions, and React
	// Native status via DetectReactNative — both need an extra device
	// round-trip, so this list returns the moment `pm list packages` itself
	// is parsed instead of blocking on them too.
	apps := make([]App, 0, len(byID))
	for bundleID, e := range byID {
		apps = append(apps, App{
			BundleID: bundleID,
			Path:     e.path,
			Type:     "User",
		})
	}

	sort.SliceStable(apps, func(i, j int) bool {
		a, b := strings.ToLower(apps[i].Label()), strings.ToLower(apps[j].Label())
		if a == b {
			return apps[i].BundleID < apps[j].BundleID
		}
		return a < b
	})
	return apps, nil
}

// FetchAppVersions implements AppVersionFetcher for Android emulators.
func (m *androidManager) FetchAppVersions(ctx context.Context, id string, bundleIDs []string) map[string]string {
	serial, err := resolveAndroidSerial(ctx, id)
	if err != nil {
		return nil
	}
	d, err := gadbDevice(serial)
	if err != nil {
		return nil
	}
	return androidFetchVersions(m.logger, d, bundleIDs)
}

// DetectReactNative implements ReactNativeDetector for Android emulators.
func (m *androidManager) DetectReactNative(ctx context.Context, id string, app App) bool {
	serial, err := resolveAndroidSerial(ctx, id)
	if err != nil {
		return false
	}
	d, err := gadbDevice(serial)
	if err != nil {
		return false
	}
	return detectReactNativeApp(ctx, m.logger, d, app.BundleID, app.Path)
}

// detectReactNativeApp reports whether the APK at apkPath is a React Native
// app. It reads the APK's entry list straight off the device (see apk.go)
// and looks for a JS bundle or a React/Hermes native library; the result is
// cached in rnDetectCache, keyed by bundleID and apkPath so a reinstall or
// update invalidates it.
//
// Checking legacyNativeLibraryDir or shelling out to `unzip` both proved
// unreliable: modern React Native builds set extractNativeLibs="false" (the
// AGP default), so their .so files are read straight out of the APK and
// never extracted to disk, and `unzip` is not guaranteed to be symlinked
// into the on-device toybox.
func detectReactNativeApp(ctx context.Context, logger *logging.Logger, d gadb.Device, bundleID, apkPath string) bool {
	if apkPath == "" {
		return false
	}
	key := bundleID + "@" + apkPath
	if v, ok := rnDetectCache.Load(key); ok {
		return v.(bool)
	}
	isRN := probeReactNativeAPK(ctx, logger, d.Serial(), apkPath)
	rnDetectCache.Store(key, isRN)
	return isRN
}

// probeReactNativeAPK inspects one APK's entry names on the device. A read
// failure is reported as "not React Native": the mark is a convenience, and
// a missing badge is better than a failed app list.
func probeReactNativeAPK(ctx context.Context, logger *logging.Logger, serial, apkPath string) bool {
	names, err := apkEntryNames(ctx, logger, serial, apkPath)
	if err != nil {
		logger.LogError("read apk entries for "+apkPath, err)
		return false
	}
	for _, name := range names {
		if isReactNativeEntryName(name) {
			return true
		}
	}
	return false
}

// androidFetchVersions returns a bundleID→versionName map, one
// `dumpsys package <id>` call per bundle ID. A single scrape of `dumpsys
// package packages` (the whole device) used to back this, but its output
// format varies enough across Android versions/vendor skins (observed
// missing versionName for a subset of packages on a real MIUI/Android 11
// device) that it silently dropped entries; scoping the dump to one package
// at a time is what `adb shell dumpsys package <id>` is meant for and is
// far smaller, so nothing gets lost or truncated. Callers already bound
// concurrency across apps (see model.enrichAppsCmd), so this runs
// sequentially.
func androidFetchVersions(logger *logging.Logger, d gadb.Device, bundleIDs []string) map[string]string {
	versions := make(map[string]string, len(bundleIDs))
	for _, id := range bundleIDs {
		out, err := d.RunShellCommand("dumpsys", "package", id)
		logger.LogExec("adb shell", []string{"dumpsys", "package", id}, out, err)
		if err != nil {
			continue
		}
		if v := parseDumpsysVersionName(out); v != "" {
			versions[id] = v
		}
	}
	return versions
}

// parseDumpsysVersionName extracts the first "versionName=" value from a
// `dumpsys package <id>` block.
func parseDumpsysVersionName(out string) string {
	for line := range strings.SplitSeq(out, "\n") {
		trimmed := strings.TrimSpace(line)
		if after, ok := strings.CutPrefix(trimmed, "versionName="); ok {
			if parts := strings.Fields(after); len(parts) > 0 {
				return parts[0]
			}
		}
	}
	return ""
}

// StreamLogs implements LogStreamer for Android emulators. It launches the app
// via `adb shell monkey`, resolves its PID with `pidof`, then streams
// `adb logcat --pid=<pid>`. If the PID cannot be resolved, logcat runs
// unfiltered for the device.
func (m *androidManager) StreamLogs(parent context.Context, dev Device, app App) (*LogStream, error) {
	ctx, cancel := context.WithCancel(parent)

	serial, err := resolveAndroidSerial(ctx, dev.ID)
	if err != nil {
		cancel()
		return nil, fmt.Errorf("find serial for %s: %w", dev.ID, err)
	}

	d, err := gadbDevice(serial)
	if err != nil {
		cancel()
		return nil, err
	}

	// Best-effort launch so the process exists before we ask for its PID.
	_, _ = d.RunShellCommand("monkey", "-p", app.BundleID, "-c", "android.intent.category.LAUNCHER", "1")

	// Build logcat args; add --pid filter when we can resolve it.
	logcatArgs := []string{"-s", serial, "logcat", "-v", "time"}
	if pidOut, err := d.RunShellCommand("pidof", "-s", app.BundleID); err == nil {
		if pid := strings.TrimSpace(pidOut); pid != "" {
			logcatArgs = append(logcatArgs, "--pid="+pid)
		}
	}

	cmd := exec.CommandContext(ctx, "adb", logcatArgs...)

	stdout, err := cmd.StdoutPipe()
	if err != nil {
		cancel()
		return nil, fmt.Errorf("stdout pipe: %w", err)
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		cancel()
		return nil, fmt.Errorf("stderr pipe: %w", err)
	}
	if err := cmd.Start(); err != nil {
		cancel()
		return nil, fmt.Errorf("adb logcat: %w", err)
	}

	lines := make(chan string, 256)
	done := make(chan error, 1)

	scan := func(r io.Reader, wg *sync.WaitGroup) {
		defer wg.Done()
		s := bufio.NewScanner(r)
		s.Buffer(make([]byte, 64*1024), 1024*1024)
		for s.Scan() {
			select {
			case lines <- s.Text():
			case <-ctx.Done():
				return
			}
		}
	}

	var wg sync.WaitGroup
	wg.Add(2)
	go scan(stdout, &wg)
	go scan(stderr, &wg)

	go func() {
		wg.Wait()
		close(lines)
		done <- cmd.Wait()
		close(done)
	}()

	return &LogStream{Lines: lines, Done: done, Stop: cancel}, nil
}

// Info implements InfoLister for Android emulators. It reads static metadata
// from the AVD config.ini on disk and, when the device is running, queries
// live properties via `adb shell getprop`.
func (m *androidManager) Info(ctx context.Context, dev Device) (DeviceInfo, error) {
	info := DeviceInfo{}
	add := func(k, v string) {
		if v == "" {
			v = "—"
		}
		info.Fields = append(info.Fields, InfoField{Key: k, Value: v})
	}

	add("Name", dev.Name)
	add("AVD", dev.ID)
	add("Platform", string(dev.Platform))
	add("Status", string(dev.Status))

	// Parse config.ini for static AVD metadata.
	cfg := avdConfig(dev.ID)

	if api := apiFromSysdir(cfg["image.sysdir.1"]); api != "" {
		add("API Level", api)
	}
	if v := cfg["tag.display"]; v != "" {
		add("Type", v)
	}
	if v := cfg["abi.type"]; v != "" {
		add("Architecture", v)
	}
	if v := cfg["hw.cpu.ncore"]; v != "" {
		add("CPU Cores", v)
	}
	if ram := cfg["hw.ramSize"]; ram != "" {
		add("RAM", ram+" MB")
	}
	if w, h := cfg["hw.lcd.width"], cfg["hw.lcd.height"]; w != "" && h != "" {
		add("Resolution", w+"×"+h)
	}
	if d := cfg["hw.lcd.density"]; d != "" {
		add("Density", d+" dpi")
	}
	if sz := cfg["disk.dataPartition.size"]; sz != "" {
		add("Storage", formatPartitionSize(sz))
	}
	if dev := cfg["hw.device.name"]; dev != "" {
		add("Device", dev)
	}

	// Live properties — only when the emulator is running.
	if dev.Status == StatusRunning {
		if serial, err := resolveAndroidSerial(ctx, dev.ID); err == nil {
			if d, err := gadbDevice(serial); err == nil {
				props := adbProps(m.logger, d, []string{
					"ro.build.version.release",
					"ro.build.version.sdk",
					"ro.build.display.id",
					"ro.product.model",
				})
				if v := props["ro.build.version.release"]; v != "" {
					add("Android", v)
				}
				if v := props["ro.build.version.sdk"]; v != "" {
					add("SDK", v)
				}
				if v := props["ro.build.display.id"]; v != "" {
					add("Build", v)
				}
				if v := props["ro.product.model"]; v != "" {
					add("Model", v)
				}
				add("ADB Serial", serial)
			}
		}
	}

	return info, nil
}

// avdConfig reads ~/.android/avd/<name>.avd/config.ini and returns a key→value
// map. Missing file or parse errors produce an empty map (best-effort).
func avdConfig(avdName string) map[string]string {
	home, err := os.UserHomeDir()
	if err != nil {
		return map[string]string{}
	}
	path := filepath.Join(home, ".android", "avd", avdName+".avd", "config.ini")
	f, err := os.Open(path)
	if err != nil {
		return map[string]string{}
	}
	defer func() { _ = f.Close() }()

	cfg := make(map[string]string)
	s := bufio.NewScanner(f)
	for s.Scan() {
		k, v, ok := strings.Cut(s.Text(), "=")
		if !ok {
			continue
		}
		cfg[strings.TrimSpace(k)] = strings.TrimSpace(v)
	}
	return cfg
}

// apiFromSysdir extracts the API level from a sysdir path like
// "system-images/android-33/google_apis_playstore/x86_64/".
func apiFromSysdir(sysdir string) string {
	for part := range strings.SplitSeq(sysdir, "/") {
		if after, ok := strings.CutPrefix(part, "android-"); ok && after != "" {
			return after
		}
	}
	return ""
}

// adbProps fetches the given getprop keys from a running emulator in a single
// shell invocation and returns a key→value map.
func adbProps(logger *logging.Logger, d gadb.Device, keys []string) map[string]string {
	cmds := make([]string, len(keys))
	for i, k := range keys {
		cmds[i] = "getprop " + k
	}
	out, err := d.RunShellCommand("sh", "-c", strings.Join(cmds, "; "))
	logger.LogExec("adb shell", append([]string{"getprop"}, keys...), out, err)
	if err != nil {
		return map[string]string{}
	}
	result := make(map[string]string, len(keys))
	lines := strings.Split(strings.TrimSpace(out), "\n")
	for i, k := range keys {
		if i < len(lines) {
			result[k] = strings.TrimSpace(lines[i])
		}
	}
	return result
}

// formatPartitionSize converts a raw size string (bytes or with K/M/G suffix)
// from config.ini into a human-readable form.
func formatPartitionSize(s string) string {
	s = strings.TrimSpace(s)
	if len(s) == 0 {
		return s
	}
	suffix := s[len(s)-1]
	switch suffix {
	case 'K', 'k':
		return s[:len(s)-1] + " KB"
	case 'M', 'm':
		return s[:len(s)-1] + " MB"
	case 'G', 'g':
		return s[:len(s)-1] + " GB"
	}
	// Raw bytes
	var b int64
	_, _ = fmt.Sscanf(s, "%d", &b)
	if b == 0 {
		return s
	}
	return formatBytes(b)
}
