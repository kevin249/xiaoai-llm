package main

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"time"
)

type testMixerControl struct{ muted, fail bool }

func (c *testMixerControl) Mute() error {
	if c.fail {
		return errors.New("mixer unavailable")
	}
	c.muted = true
	return nil
}

func (c *testMixerControl) Restore() error { c.muted = false; return nil }

func stereoGain() ([2]float64, error) { return [2]float64{0, 0.1}, nil }

func TestDialogPlaybackKeepsNativeAudioMutedThroughLastPart(t *testing.T) {
	voice, notify := new(testMixerControl), new(testMixerControl)
	a := &dialogAudio{voice: voice, notify: notify, readGain: stereoGain}
	if err := a.acquire(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = a.restore() })
	conf, err := os.ReadFile(a.config)
	if err != nil || !strings.Contains(string(conf), "ttable.0.0 0.000000000000") || !strings.Contains(string(conf), "ttable.1.1 0.100000000000") {
		t.Fatalf("PCM did not preserve stereo gain: %s %v", conf, err)
	}
	now := time.Now()
	d := &modelDialog{ctx: context.Background(), audio: a, phase: "next", chunks: []string{"first", "second"}, next: now, until: now.Add(time.Minute), rendered: make(chan renderedPart, 1)}
	started := make(chan string, 1)
	d.render = func(ctx context.Context, part, config string) error {
		if config != a.config {
			return errors.New("wrong PCM")
		}
		started <- part
		return nil
	}
	restoreMaster := func() error { return nil }
	d.event("speak", "native answer", now)
	for i, part := range d.chunks {
		d.tick(now, restoreMaster, false)
		select {
		case got := <-started:
			if got != part {
				t.Fatalf("got %q", got)
			}
		case <-time.After(time.Second):
			t.Fatal("model playback stalled")
		}
		d.event("playback", "tts-start", now)
		select {
		case done := <-d.rendered:
			d.rendered <- done
		case <-time.After(time.Second):
			t.Fatal("render did not finish")
		}
		d.tick(now, restoreMaster, false)
		if !voice.muted || !notify.muted {
			t.Fatalf("native audible during part %d", i+1)
		}
		now = now.Add(time.Second)
	}
	d.tick(now.Add(5*time.Second), restoreMaster, false)
	if !voice.muted || !notify.muted {
		t.Fatal("native tail leaked after model finished")
	}
	d.event("playback", "tts-end", now.Add(6*time.Second))
	d.tick(now.Add(7*time.Second), restoreMaster, false)
	if voice.muted || notify.muted {
		t.Fatal("ordinary XiaoAI volume was not restored")
	}
}

func TestDialogIsolationRollsBackPartialFailure(t *testing.T) {
	v, n := new(testMixerControl), &testMixerControl{fail: true}
	a := &dialogAudio{voice: v, notify: n, readGain: stereoGain}
	if a.acquire() == nil || v.muted || n.muted || a.config != "" {
		t.Fatal("partial isolation retained")
	}
}
