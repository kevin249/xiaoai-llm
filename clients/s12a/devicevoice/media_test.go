// SPDX-License-Identifier: Apache-2.0
package devicevoice

import (
	"errors"
	"fmt"
	"os"
	"strconv"
	"testing"
)

func TestX08EMediaRecovery(t *testing.T) {
	dir := t.TempDir()
	volume := 8
	fail := false
	run := func(args ...string) ([]byte, error) {
		if fail {
			return nil, errors.New("unavailable")
		}
		if len(args) == 3 && args[0] == "--set" && args[2] == "--get" {
			var err error
			volume, err = strconv.Atoi(args[1])
			if err != nil {
				t.Fatal(err)
			}
		} else if len(args) != 1 || args[0] != "--get" {
			t.Fatalf("unexpected media args %q", args)
		}
		return []byte(fmt.Sprintf("[v] volume is %d in range [0..15]\n", volume)), nil
	}
	g := NewMediaGate(dir)
	g.run = run
	for i := 0; i < 2; i++ {
		if err := g.Mute(); err != nil || volume != 0 {
			t.Fatalf("mute: %d, %v", volume, err)
		}
	}
	// A restarted process must recover, even after a failed recovery attempt.
	g = NewMediaGate(dir)
	g.run = run
	fail = true
	if err := g.Restore(); err == nil {
		t.Fatal("lost error")
	}
	fail = false
	if err := g.Restore(); err != nil || volume != 8 {
		t.Fatalf("restore: %d, %v", volume, err)
	}
	if err := g.Mute(); err != nil {
		t.Fatal(err)
	}
	volume = 3
	if err := g.Restore(); err != nil || volume != 3 {
		t.Fatal("manual volume overwritten", err)
	}
	volume = 0
	if err := g.Mute(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(g.path); !os.IsNotExist(err) {
		t.Fatal("unexpected restore record")
	}
}

func TestRejectUnknownMediaOutput(t *testing.T) {
	for _, out := range []string{"permission denied", "[v] volume is 2 in range [1..7]", "[v] volume is 18 in range [0..15]"} {
		g := NewMediaGate(t.TempDir())
		g.run = func(args ...string) ([]byte, error) {
			if len(args) != 1 {
				t.Fatal("attempted write after unsupported output")
			}
			return []byte(out), nil
		}
		if g.Mute() == nil {
			t.Fatalf("accepted %q", out)
		}
	}
}

func TestLocalSpeakerProfile(t *testing.T) {
	for _, tc := range []struct{ model, device, sdk, want string }{
		{"LX04", "mi_lx04", "27", "LX04"}, {"X08E", "mico", "28", "X08E"}, {"Redmi", "mi_x08e", "28", "X08E"},
		{"X08C", "mi_x08c", "28", ""}, {"X08E", "mi_x08e", "27", ""}, {"LX04", "mi_lx04", "28", ""},
	} {
		got, err := localHardware(tc.model, tc.device, tc.sdk)
		if got != tc.want || (err == nil) != (tc.want != "") {
			t.Fatalf("unexpected profile for %+v: %q", tc, got)
		}
	}
}
