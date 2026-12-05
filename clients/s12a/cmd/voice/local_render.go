package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/hajimehoshi/go-mp3"
	"io"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// Ask the firmware's own text-to-speech service to render a file, as its
// tts_play.sh does. A successful aplay exit marks the end of this particular file.
func synthesizeSpeech(ctx context.Context, text string) (*os.File, error) {
	return synthesizeWithin(ctx, text, 20*time.Second)
}

func synthesizeWithin(ctx context.Context, text string, timeout time.Duration) (*os.File, error) {
	var nonce [6]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		return nil, err
	}
	caller := "xs" + hex.EncodeToString(nonce[:])
	t := synthesisTrace{caller: caller}
	t.poll()
	payload, _ := json.Marshal(map[string]any{"text": text, "caller": caller, "codec": "mp3", "save": 1, "play": 0})
	callCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	type result struct {
		out []byte
		err error
	}
	done := make(chan result, 1)
	go func() {
		b, err := exec.CommandContext(callCtx, "/bin/ubus", "-t", "20", "call", "mibrain", "text_to_speech", string(payload)).Output()
		done <- result{b, err}
	}()
	tick := time.NewTicker(150 * time.Millisecond)
	defer tick.Stop()
	var grace <-chan time.Time
	var callErr error
	for {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case res := <-done:
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			if res.err == nil {
				return openSynthReply(res.out)
			}
			callErr = res.err
			grace = time.After(6 * time.Second)
		case <-grace:
			return nil, fmt.Errorf("native synthesis failed without a completed file for %s: %w", caller, callErr)
		case <-tick.C:
		}
		t.poll()
		if ctx.Err() == nil {
			if f := t.completedFile(); f != nil {
				log.Printf("dialog synthesized file ready id=%s rpc_failed=%t", t.dialog, callErr != nil)
				return f, nil
			}
		}
	}
}

func openSynthReply(out []byte) (*os.File, error) {
	var ret struct {
		Code int
		Info json.RawMessage
	}
	if json.Unmarshal(out, &ret) != nil || ret.Code != 0 {
		return nil, errors.New("native synthesis rejected")
	}
	data := ret.Info
	if len(data) > 0 && data[0] == '"' {
		var s string
		if json.Unmarshal(data, &s) != nil {
			return nil, errors.New("invalid synthesis response")
		}
		data = []byte(s)
	}
	var result struct{ Path string }
	if json.Unmarshal(data, &result) != nil {
		return nil, errors.New("native synthesis returned no file")
	}
	p := filepath.Clean(result.Path)
	if !filepath.IsAbs(p) {
		return nil, errors.New("invalid native audio path")
	}
	f, e := os.Open(p)
	if e != nil {
		return nil, errors.New("native audio file unavailable")
	}
	if strings.HasPrefix(p, "/tmp/") {
		_ = os.Remove(p)
	}
	return f, nil
}

// Warm the short prompt once so a summon does not wait on network synthesis.
// A failed warm-up leaves ordinary on-demand rendering available.
func roomSpeechRenderer(ctx context.Context) func(context.Context, string, string) error {
	var welcome []byte
	ready := make(chan struct{})
	go func() {
		defer close(ready)
		f, err := synthesizeSpeech(ctx, "请说")
		if err != nil {
			return
		}
		defer f.Close()
		data, err := io.ReadAll(io.LimitReader(f, 256*1024+1))
		if err == nil && len(data) >= 12 && len(data) <= 256*1024 {
			welcome = data
		}
	}()
	return func(ctx context.Context, text, config string) error {
		if text == "请说" {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-ready:
			}
			if len(welcome) > 0 {
				return playSpeech(ctx, bytes.NewReader(welcome), config)
			}
		}
		f, err := synthesizeSpeech(ctx, text)
		if err != nil {
			return err
		}
		defer f.Close()
		return playSpeech(ctx, f, config)
	}
}

func playSpeech(ctx context.Context, f io.ReadSeeker, config string) error {
	var header [12]byte
	if _, e := io.ReadFull(f, header[:]); e != nil {
		return errors.New("empty native audio file")
	}
	f.Seek(0, 0)
	var cmd *exec.Cmd
	if bytes.Equal(header[:4], []byte("RIFF")) && bytes.Equal(header[8:12], []byte("WAVE")) {
		cmd = exec.CommandContext(ctx, "/usr/bin/aplay", "-q", "-D", "xiaoseek_model", "-t", "wav")
		cmd.Stdin = f
	} else {
		dec, err := mp3.NewDecoder(f)
		if err != nil {
			return errors.New("unsupported native TTS audio format")
		}
		cmd = exec.CommandContext(ctx, "/usr/bin/aplay", "-q", "-D", "xiaoseek_model", "-t", "raw", "-f", "S16_LE", "-c", "2", "-r", fmt.Sprint(dec.SampleRate()))
		cmd.Stdin = dec
	}
	cmd.Env = modelPlayerEnv(config)
	if cmd.Run() != nil {
		return errors.New("audio output did not finish")
	}
	return nil
}
