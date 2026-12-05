//go:build !s12a

// Public adaptation: configurable room routing and deployment-neutral packaging.
// LX04 voice adapter for a local Home Assistant webhook.
package main

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"

	"xiaobot/devicevoice"
)

func main() {
	if len(os.Args) == 3 && os.Args[1] == "--music-audio" {
		if err := guardMusicAudio(os.Args[2]); err != nil {
			log.Fatal(err)
		}
		return
	}
	if len(os.Args) != 2 {
		log.Fatal("expected private configuration path")
	}
	file := os.Args[1]
	secret, err := os.ReadFile(file)
	if err != nil {
		log.Fatal("configuration unavailable")
	}
	endpoint := strings.TrimSpace(string(secret))
	gate := &devicevoice.AudioGate{Path: filepath.Join(filepath.Dir(file), "restore.json")}
	if !devicevoice.SupportedAudioService() || gate.Restore() != nil {
		log.Fatal("audio service unavailable")
	}
	if len(os.Getenv("LX04_CHECK")) > 0 {
		fmt.Println("audio interface ready")
		return
	}
	ctx, cancel := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	defer cancel()
	logStart := "1"
	if since := os.Getenv("X08E_LOG_START"); since != "" {
		logStart = since
		// The Android service owns stdin. Restore audio if the service disappears.
		go func() { _, _ = io.Copy(io.Discard, os.Stdin); cancel() }()
	}
	defer gate.Restore()
	dir := filepath.Dir(file)
	if err := restoreMusicAudio(filepath.Join(dir, "native-playback.restore")); err != nil {
		log.Fatal("native playback recovery failed")
	}
	var music musicGuard
	defer music.stop()
	x08e := os.Getenv("X08E_MUSIC_FOCUS") != ""

	args := []string{"-T", logStart, "-v", "raw", "MICO.speech:I", "MICO.cap:I", "*:S"}
	if x08e {

		args = []string{"-T", logStart, "-b", "main", "-b", "system", "-b", "events", "-v", "brief", "am_create_activity:I", "am_finish_activity:I", "MICO.speech:D", "MICO.cap:I", "MICO.player:D", "XiaoSeekX08E:I", "*:S"}
	}
	cmd := exec.CommandContext(ctx, "/system/bin/logcat", args...)
	stdout, err := cmd.StdoutPipe()
	if err != nil || cmd.Start() != nil {
		log.Fatal("speech log unavailable")
	}
	events := make(chan message, 64)
	go func() {
		defer close(events)
		scan := bufio.NewScanner(stdout)
		scan.Buffer(make([]byte, 65536), 1<<20)
		for scan.Scan() {
			line := scan.Text()

			e := devicevoice.ParseEvent(line)
			if x08e {
				if kind, value := roomInstruction(line); kind != "" {
					e = devicevoice.Event{Kind: kind, Text: value}
				}
			}
			if e.Kind == "" && x08e {
				if event := x08ePlaybackEvent(line); event != "" {
					e = devicevoice.Event{Kind: "playback", Text: event}
				}
			}
			if e.Kind != "" {
				select {
				case events <- message{e.Kind, e.Text}:
				case <-ctx.Done():
					return
				}
			}
		}
	}()
	runSession(ctx, events, endpoint, dir, gate, &music, x08e, nil)
}
