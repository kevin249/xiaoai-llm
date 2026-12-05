package main

import (
	"bytes"
	"context"
	"encoding/binary"
	"math"
	"os/exec"
	"time"
)

// Use the same 262.5 ms bell as X08E 3.5. A successful foreground aplay
// includes PCM drain, so its completion can hand the microphone to the user.
func dialogCuePCM() []byte {
	const frames, rate = 4200, 16000
	pcm := make([]byte, 2*frames)
	for i := 0; i < frames; i++ {
		t := float64(i) / rate
		env := math.Min(1, float64(i)/90) * math.Exp(-18*t) * math.Min(1, float64(frames-1-i)/180)
		wave := math.Sin(2*math.Pi*480*t) + 0.32*math.Sin(2*math.Pi*770*t)
		binary.LittleEndian.PutUint16(pcm[2*i:], uint16(int16(9500*env*wave)))
	}
	return pcm
}

func playDialogCue(ctx context.Context, config string) error {
	cmd := exec.CommandContext(ctx, "/usr/bin/aplay", "-q", "-D", "xiaoseek_model", "-t", "raw", "-f", "S16_LE", "-r", "16000", "-c", "1")
	cmd.Env = modelPlayerEnv(config)
	cmd.Stdin = bytes.NewReader(dialogCuePCM())
	return cmd.Run()
}

func (d *modelDialog) startPlayback(phase, text string, now time.Time) {
	timeout := 95 * time.Second
	rate := d.rateTenths
	rated := phase == "render" && rate >= 5 && rate <= 15 && rate != 10
	if rated {
		timeout = timeout * 10 / time.Duration(rate)
	}
	if phase == "cue" {
		timeout = 4 * time.Second
	}
	ctx, cancel := context.WithTimeout(d.ctx, timeout)
	d.renderCancel = cancel
	d.generation++
	seq, config := d.generation, d.audio.config
	d.phase = phase
	d.until = now.Add(timeout + time.Second)
	go func() {
		defer cancel()
		var err error
		if phase == "cue" {
			err = d.cue(ctx, config)
		} else if rated {
			err = playNativeAtRate(ctx, text, config, rate)
		} else {
			err = d.render(ctx, text, config)
		}
		select {
		case d.rendered <- renderedPart{seq, err}:
		case <-d.ctx.Done():
		}
	}()
}
