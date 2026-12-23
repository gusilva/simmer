package device

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

const androidBootTestTimeout = 10 * time.Second

// Run the real Boot in a disposable parent, with a fake emulator on PATH.
// Signals target only that parent's private process group, never the test
// runner or a real emulator. A live echo connection distinguishes a running
// emulator from a dead process whose PID still exists as a zombie.
func TestAndroidBootSurvivesParentExit(t *testing.T) {
	tests := []struct {
		name   string
		signal syscall.Signal
	}{
		{name: "normal exit"},
		{name: "terminal hangup", signal: syscall.SIGHUP},
		{name: "interrupt", signal: syscall.SIGINT},
		{name: "terminate", signal: syscall.SIGTERM},
		{name: "forced exit", signal: syscall.SIGKILL},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			listener, err := net.ListenTCP("tcp", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)})
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = listener.Close() })
			if err := listener.SetDeadline(time.Now().Add(androidBootTestTimeout)); err != nil {
				t.Fatal(err)
			}

			binary, err := os.Executable()
			if err != nil {
				t.Fatal(err)
			}
			binDir := t.TempDir()
			script := "#!/bin/sh\nSIMMER_ANDROID_BOOT_HELPER=emulator exec \"$SIMMER_ANDROID_BOOT_BINARY\" -test.run=^TestAndroidBootHelperProcess$ -- \"$@\"\n"
			if err := os.WriteFile(filepath.Join(binDir, "emulator"), []byte(script), 0o700); err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(t.Context(), androidBootTestTimeout)
			defer cancel()
			parent := exec.CommandContext(ctx, binary, "-test.run=^TestAndroidBootHelperProcess$")
			parent.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
			parent.Env = append(os.Environ(),
				"SIMMER_ANDROID_BOOT_HELPER=launcher",
				"SIMMER_ANDROID_BOOT_BINARY="+binary,
				"SIMMER_ANDROID_BOOT_ADDRESS="+listener.Addr().String(),
				"PATH="+binDir,
			)
			stdin, err := parent.StdinPipe()
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = stdin.Close() })
			stdout, err := parent.StdoutPipe()
			if err != nil {
				t.Fatal(err)
			}
			var stderr bytes.Buffer
			parent.Stderr = &stderr
			if err := parent.Start(); err != nil {
				t.Fatal(err)
			}
			var waitErr error
			done := make(chan struct{})
			go func() {
				waitErr = parent.Wait()
				close(done)
			}()
			t.Cleanup(func() {
				_ = parent.Process.Kill()
				<-done
				if t.Failed() && stderr.Len() > 0 {
					t.Log(stderr.String())
				}
			})
			ready, err := bufio.NewReader(stdout).ReadString('\n')
			if err != nil || ready != "booted\n" {
				t.Fatalf("Boot did not return: ready=%q, err=%v", ready, err)
			}

			conn, err := listener.AcceptTCP()
			if err != nil {
				t.Fatalf("emulator did not start after boot-context cancellation: %v", err)
			}
			// Closing the connection also stops the fake emulator; its deadline
			// bounds its lifetime even if the test fails before accepting it.
			t.Cleanup(func() { _ = conn.Close() })
			if err := conn.SetDeadline(time.Now().Add(androidBootTestTimeout)); err != nil {
				t.Fatal(err)
			}
			var child androidBootProcess
			if err := json.NewDecoder(conn).Decode(&child); err != nil {
				t.Fatal(err)
			}
			if child.PID != child.SessionID || child.PID != child.ProcessGroup {
				t.Errorf("emulator not detached: pid=%d, session=%d, process group=%d", child.PID, child.SessionID, child.ProcessGroup)
			}
			if want := []string{"-avd", "Pixel Test AVD"}; !slices.Equal(child.Args, want) {
				t.Errorf("emulator args = %q, want %q", child.Args, want)
			}
			assertAndroidEmulatorAlive(t, conn)

			if tt.signal == 0 {
				if err := stdin.Close(); err != nil {
					t.Fatal(err)
				}
			} else {
				// Guard the group signal even if the fixture is later changed.
				pgid, err := syscall.Getpgid(parent.Process.Pid)
				if err != nil || pgid != parent.Process.Pid {
					t.Fatalf("parent is not in its own process group: pgid=%d, err=%v", pgid, err)
				}
				if err := syscall.Kill(-pgid, tt.signal); err != nil {
					t.Fatal(err)
				}
			}
			<-done
			if tt.signal == 0 {
				if waitErr != nil {
					t.Fatalf("parent exit: %v", waitErr)
				}
			} else {
				var exitErr *exec.ExitError
				if !errors.As(waitErr, &exitErr) || exitErr.Sys().(syscall.WaitStatus).Signal() != tt.signal {
					t.Fatalf("parent exit = %v, want signal %v", waitErr, tt.signal)
				}
			}
			assertAndroidEmulatorAlive(t, conn)
		})
	}
}

func assertAndroidEmulatorAlive(t *testing.T, conn net.Conn) {
	t.Helper()
	if _, err := io.WriteString(conn, "ping"); err != nil {
		t.Fatalf("emulator is not running: %v", err)
	}
	var reply [4]byte
	if _, err := io.ReadFull(conn, reply[:]); err != nil {
		t.Fatalf("emulator is not running: %v", err)
	}
	if string(reply[:]) != "ping" {
		t.Fatalf("emulator reply = %q, want ping", reply)
	}
}

type androidBootProcess struct {
	PID          int
	SessionID    int
	ProcessGroup int
	Args         []string
}

// The launcher stays alive until stdin closes or a signal terminates it.
// The emulator reports its OS identity, then echoes until disconnected.
func TestAndroidBootHelperProcess(t *testing.T) {
	switch os.Getenv("SIMMER_ANDROID_BOOT_HELPER") {
	case "launcher":
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		m := &androidManager{}
		if err := m.Boot(ctx, "Pixel Test AVD"); err != nil {
			t.Fatal(err)
		}
		// The TUI cancels its boot context as soon as Boot returns. This must
		// not stop the emulator, including while it is still starting up.
		cancel()
		fmt.Println("booted")
		_, _ = io.Copy(io.Discard, os.Stdin)
	case "emulator":
		conn, err := net.DialTimeout("tcp", os.Getenv("SIMMER_ANDROID_BOOT_ADDRESS"), androidBootTestTimeout)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = conn.Close() }()
		if err := conn.SetDeadline(time.Now().Add(androidBootTestTimeout)); err != nil {
			t.Fatal(err)
		}
		sid, err := unix.Getsid(0)
		if err != nil {
			t.Fatal(err)
		}
		info := androidBootProcess{os.Getpid(), sid, syscall.Getpgrp(), flag.Args()}
		if err := json.NewEncoder(conn).Encode(info); err != nil {
			t.Fatal(err)
		}
		_, _ = io.Copy(conn, conn)
	}
}

func TestAndroidBootStartError(t *testing.T) {
	for _, broken := range []bool{false, true} {
		name := "missing executable"
		if broken {
			name = "invalid executable"
		}
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			t.Setenv("PATH", dir)
			if broken {
				if err := os.WriteFile(filepath.Join(dir, "emulator"), []byte("not an executable"), 0o700); err != nil {
					t.Fatal(err)
				}
			}
			m := &androidManager{}
			err := m.Boot(t.Context(), "Pixel_Test")
			if err == nil || !strings.Contains(err.Error(), "emulator -avd Pixel_Test") || errors.Unwrap(err) == nil {
				t.Fatalf("Boot error = %v, want wrapped emulator launch error", err)
			}
		})
	}
}
