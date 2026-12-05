package main

import (
	"context"
	"encoding/json"
	"os/exec"
	"regexp"
	"time"
)

// The firmware logs the dialog ID on both sides of its TTS playback group.
// AIVS FinishSpeakStream and Dialog.Finish can precede actual sound output.
var playerGroupLine = regexp.MustCompile(` mediaplayer\[[0-9]+\]: next_command start,prev_item->dialog_id is ([0-9a-f]{32}), prev_item->media_src is [^,]*, prev_item->play_action is alarm(start|stop),`)

func followPlayerLog(ctx context.Context, emit func(message)) {
	var cursor logCursor
	tick := time.NewTicker(200 * time.Millisecond)
	defer tick.Stop()
	for {
		cursor.poll("/var/log/messages", func(line []byte) {
			if match := playerGroupLine.FindSubmatch(line); match != nil {
				emit(message{Kind: "player-group", Text: string(match[2]), DialogID: string(match[1])})
			}
		})
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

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
	var speechID, previewID string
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
				if speechID != m.DialogID {
					playing = false
				}
				speechID = m.DialogID
				speech = true
				changed = time.Now()
				idle = 0
			case m.Kind == "playback" && m.Text == "preview-start":
				previewID = m.DialogID
				speechID = ""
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
						out(message{Kind: "playback", Text: "tts-start", DialogID: speechID})
					} else if !preview {
						preview = true
						out(message{Kind: "playback", Text: "preview-start"})
					}
				}
				continue
			}
			idle++
			if idle < 2 || (!playing && time.Since(changed) < 2*time.Second) {
				continue
			}
			if preview {
				out(message{Kind: "playback", Text: "preview-end", DialogID: previewID})
			}
			if speech {
				if playing {
					out(message{Kind: "playback", Text: "tts-end", DialogID: speechID})
				} else {
					out(message{Kind: "playback", Text: "tts-idle"})
				}
			}
			playing, speech, preview = false, false, false
			speechID = ""
			previewID = ""
		}
	}
}
