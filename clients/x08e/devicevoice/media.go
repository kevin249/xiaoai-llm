// Public adaptation: configurable room routing and deployment-neutral packaging.
// SPDX-License-Identifier: Apache-2.0
package devicevoice

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"sync"
	"time"
)

// X08E uses the Android 9 media command, which resolves the audio interface
// through its own framework. No LX04 Binder transaction IDs are used here.
type MediaGate struct {
	mu   sync.Mutex
	path string
	run  func(...string) ([]byte, error)
}

func NewMediaGate(dir string) *MediaGate {
	return &MediaGate{path: filepath.Join(dir, ".media-restore.json"), run: func(args ...string) ([]byte, error) {
		ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
		defer cancel()
		return exec.CommandContext(ctx, "/system/bin/media", append([]string{"volume", "--stream", "3"}, args...)...).CombinedOutput()
	}}
}

var volumeLine = regexp.MustCompile(`(?m)^\s*(?:\[v\]\s+)?volume is (\d+) in range \[0\.\.(\d+)\]\s*$`)

func (g *MediaGate) volume(args ...string) (int, error) {
	out, err := g.run(append(args, "--get")...)
	if err != nil {
		return 0, fmt.Errorf("media volume command: %w", err)
	}
	m := volumeLine.FindSubmatch(out)
	if len(m) != 3 {
		return 0, errors.New("unrecognized stream 3 volume or minimum is not zero")
	}
	v, ev := strconv.Atoi(string(m[1]))
	max, em := strconv.Atoi(string(m[2]))
	if ev != nil || em != nil || max < 1 || v > max {
		return 0, errors.New("invalid media volume range")
	}
	return v, nil
}

func (g *MediaGate) Check() error {
	_, err := g.volume()
	return err
}

func (g *MediaGate) set(v int) error {
	actual, err := g.volume("--set", strconv.Itoa(v))
	if err != nil {
		return err
	}
	if actual != v {
		return fmt.Errorf("media stream reported %d after setting %d", actual, v)
	}
	return nil
}

func (g *MediaGate) Mute() error {
	g.mu.Lock()
	defer g.mu.Unlock()
	// A second question can arrive during the first answer. Never replace
	// the initial recovery record with an already-muted value.
	if _, err := os.Stat(g.path); err == nil {
		v, err := g.volume()
		if err == nil && v != 0 {
			return errors.New("media volume changed since mute")
		}
		return err
	} else if !os.IsNotExist(err) {
		return err
	}
	v, err := g.volume()
	if err != nil || v == 0 {
		return err
	}
	if err = os.WriteFile(g.path+".tmp", []byte(strconv.Itoa(v)), 0600); err != nil {
		return err
	}
	if err = os.Rename(g.path+".tmp", g.path); err != nil {
		return err
	}
	return g.set(0)
}

func (g *MediaGate) Restore() error {
	g.mu.Lock()
	defer g.mu.Unlock()
	data, err := os.ReadFile(g.path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	var saved int
	if json.Unmarshal(data, &saved) != nil || saved <= 0 {
		return errors.New("invalid media volume recovery record")
	}
	v, err := g.volume()
	if err != nil {
		return err
	}
	// Respect a manual volume change made while the answer was in flight.
	if v == 0 {
		if err := g.set(saved); err != nil {
			return err
		}
	}
	return os.Remove(g.path)
}
