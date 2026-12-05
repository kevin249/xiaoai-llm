package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"strings"
	"time"
)

// A Speak instruction may be followed by duplicate, missing or overlapping player events.
// Only a complete, unambiguous Speak -> start -> end sequence can request a microphone.
type followupTurn struct {
	turn, digest string
	started      bool
}

func (f *followupTurn) begin(now time.Time) {
	*f = followupTurn{turn: fmt.Sprintf("%016x", now.UnixNano())}
}

func (f *followupTurn) speak(text string, busy bool) {
	f.digest, f.started = "", false
	text = strings.TrimSpace(text)
	if f.turn != "" && !busy && (strings.HasSuffix(text, "？") || strings.HasSuffix(text, "?")) {
		f.digest = fmt.Sprintf("%x", sha256.Sum256([]byte(text)))
	}
}

func (f *followupTurn) playback(event string) string {
	switch event {
	case "tts-start":
		f.started = f.digest != ""
	case "tts-end":
		digest := f.digest
		started := f.started
		f.digest, f.started = "", false
		if started {
			return digest
		}
	case "preview-start":
		f.digest, f.started = "", false
	}
	return ""
}

func confirmFollowup(ctx context.Context, client *http.Client, endpoint, turn, digest string) bool {
	u, err := url.Parse(endpoint)
	if err != nil || u.Host == "" {
		return false
	}
	key := path.Base(u.Path)
	if key == "." || key == "/" {
		return false
	}
	u.Path = path.Join(path.Dir(u.Path), fmt.Sprintf("%x", sha256.Sum256([]byte("xiaoseek-followup-v1/"+key))))
	u.RawPath = ""
	body, _ := json.Marshal(map[string]string{"turn": turn, "digest": digest})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u.String(), bytes.NewReader(body))
	if err != nil {
		return false
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	var result struct {
		Listen bool `json:"listen"`
	}
	return resp.StatusCode == http.StatusOK && json.NewDecoder(io.LimitReader(resp.Body, 256)).Decode(&result) == nil && result.Listen
}
