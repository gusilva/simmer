package app

import (
	"fmt"
	"maps"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

// TestSnapshot prints one screen as plain text, for looking at a layout
// without a device or a terminal. It is what `make snapshot` runs.
func TestSnapshot(t *testing.T) {
	name := os.Getenv("SNAPSHOT_SCREEN")
	if name == "" {
		t.Skip("set SNAPSHOT_SCREEN; see make snapshot")
	}
	size := func(env string, def int) int {
		v := os.Getenv(env)
		if v == "" {
			return def
		}
		n, err := strconv.Atoi(v)
		if err != nil {
			t.Fatalf("%s: %v", env, err)
		}
		return n
	}
	all := screens(t)
	open := all[name]
	if open == nil {
		t.Fatalf("no screen %q; one of: %s", name, strings.Join(slices.Sorted(maps.Keys(all)), ", "))
	}
	m := open(screenModel(t, size("SNAPSHOT_W", 120), size("SNAPSHOT_H", 40)))
	fmt.Println(ansi.Strip(m.View().Content))
}
