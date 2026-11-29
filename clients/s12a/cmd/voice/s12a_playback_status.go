package main

import (
	"context"
	"encoding/json"
	"os/exec"
	"time"
)

func nativePlayStatus(ctx context.Context) (int, bool) {
	ctx, cancel := context.WithTimeout(ctx, 1100*time.Millisecond)
	defer cancel()
	b, err := exec.CommandContext(ctx, "/bin/ubus", "-t", "1", "call", "mediaplayer", "player_get_play_status").Output()
	if err != nil {
		return 0, false
	}
	return decodePlayStatus(b)
}
func decodePlayStatus(data []byte) (int, bool) {
	var res struct {
		Status *int
		Info   json.RawMessage
	}
	if json.Unmarshal(data, &res) != nil {
		return 0, false
	}
	if res.Status == nil && len(res.Info) > 0 {
		body := res.Info
		if body[0] == '"' {
			var s string
			if json.Unmarshal(body, &s) != nil {
				return 0, false
			}
			body = []byte(s)
		}
		var info struct{ Status *int }
		if json.Unmarshal(body, &info) == nil {
			res.Status = info.Status
		}
	}
	if res.Status == nil {
		return 0, false
	}
	switch *res.Status {
	case 0, 1, 2:
		return *res.Status, true
	}
	return 0, false
}

// Confirm native playback end against the firmware player. A stop instruction is
// only a request; the native preview can restart after the player's first pause.
func watchNative(ctx context.Context, in <-chan message, out func(message)) {
	var speech, preview, playing bool
	var changed, timeToStop time.Time
	var idle int
	tick := time.NewTicker(400 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case m := <-in:
			switch {
			case m.Kind == "speak":
				speech = true
				changed = time.Now()
				idle = 0
			case m.Kind == "playback" && m.Text == "preview-start":
				preview = true
				changed = time.Now()
				idle = 0
				timeToStop = changed.Add(time.Minute)
			case m.Kind == "playback" && m.Text == "preview-end":
				// Confirm this through the player before reporting it.
				continue
			}
			out(m)
		case <-tick.C:
			if !speech && !preview && time.Now().After(timeToStop) {
				continue
			}
			n, ok := nativePlayStatus(ctx)
			if !ok {
				idle = 0
				continue
			}
			if n == 1 {
				idle = 0
				if !playing {
					playing = true
					if speech {
						out(message{"playback", "tts-start"})
					} else if !preview {
						preview = true
						out(message{"playback", "preview-start"})
					}
				}
				continue
			}
			idle++
			if idle < 2 || (!playing && time.Since(changed) < 2*time.Second) {
				continue
			}
			if preview {
				out(message{"playback", "preview-end"})
			}
			if speech {
				out(message{"playback", "tts-end"})
			}
			playing, speech, preview = false, false, false
		}
	}
}
