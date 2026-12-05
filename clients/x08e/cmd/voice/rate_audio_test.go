package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

func TestRatedSpeechReceipt(t *testing.T) {
	for _, tc := range []struct {
		rate     int
		path     string
		accepted bool
	}{
		{5, "/api/tts_proxy/sample.wav", true}, {8, "/api/tts_proxy/sample.wav", true},
		{15, "/api/tts_proxy/sample.wav", true}, {4, "/api/tts_proxy/sample.wav", false},
		{16, "/api/tts_proxy/sample.wav", false}, {8, "https://example.com/a.wav", false},
		{8, "/api/tts_proxy/../elsewhere.wav", false},
	} {
		d := modelDialog{cfg: localSettings{Model: "X08E"}, turn: "now", phase: "waiting", until: time.Now().Add(time.Minute)}
		var packet modelDelivery
		packet.Message = "测试回答"
		packet.Data.Turn = "now"
		packet.Data.RateTenths, packet.Data.AudioPath = tc.rate, tc.path
		d.receive(packet, time.Now(), false)
		if (d.audioPath != "") != tc.accepted {
			t.Errorf("rate=%d path=%s accepted=%t", tc.rate, tc.path, d.audioPath != "")
		}
	}
}

func TestRatedSpeechCancelsPlaybackConnection(t *testing.T) {
	if runtime.GOOS != "linux" && runtime.GOOS != "android" {
		t.Skip("requires Linux abstract Unix sockets")
	}
	name := fmt.Sprintf("xiaoseek-speech-test-%d", os.Getpid())
	t.Setenv("XIAOSEEK_SPEECH_SOCKET", name)
	player, err := net.ListenUnix("unix", &net.UnixAddr{Name: "@" + name, Net: "unix"})
	if err != nil {
		t.Fatal(err)
	}
	defer player.Close()
	player.SetDeadline(time.Now().Add(5 * time.Second))
	ha := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write(make([]byte, 44))
	}))
	defer ha.Close()
	d := modelDialog{endpoint: ha.URL, audioDir: t.TempDir()}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	result := make(chan error, 1)
	go func() { result <- d.playRated(ctx, "/api/tts_proxy/sample.wav", 8) }()
	socket, err := player.AcceptUnix()
	if err != nil {
		t.Fatal(err)
	}
	defer socket.Close()
	socket.SetDeadline(time.Now().Add(5 * time.Second))
	request := bufio.NewReader(socket)
	if _, err := request.ReadString('\n'); err != nil {
		t.Fatal(err)
	}
	if rate, err := request.ReadString('\n'); err != nil || rate != "8\n" {
		t.Fatalf("unexpected speed request %q: %v", rate, err)
	}
	cancel()
	if _, err := request.ReadByte(); !errors.Is(err, io.EOF) {
		t.Fatalf("player did not receive cancellation: %v", err)
	}
	if err := <-result; err == nil {
		t.Fatal("cancelled playback reported completion")
	}
}

// Run as the XiaoSeek application UID on the paired speaker with its active
// speech socket and a current HA response.
func TestX08ERealModelDelivery(t *testing.T) {
	path := os.Getenv("XIAOSEEK_LIVE_DELIVERY")
	if path == "" || os.Getenv("XIAOSEEK_SPEECH_SOCKET") == "" {
		t.Skip("requires the paired X08E playback service and a current HA response")
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		Endpoint string
		Packet   modelDelivery
	}
	if err = json.Unmarshal(b, &fixture); err != nil {
		t.Fatal(err)
	}
	u, err := url.Parse(fixture.Endpoint)
	if err != nil || u.Host == "" {
		t.Fatal("missing HA endpoint")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	d := modelDialog{cfg: localSettings{Model: "X08E"}, ctx: ctx, endpoint: u.String(),
		phase: "waiting", turn: fixture.Packet.Data.Turn, until: time.Now().Add(time.Minute),
		audioDir: filepath.Dir(path), rendered: make(chan renderedPart, 1)}
	d.receive(fixture.Packet, time.Now(), false)
	if d.audioPath == "" || d.phase != "next" {
		t.Fatal("real answer did not select measured playback")
	}
	start := time.Now()
	d.tick(start, func() error { return nil }, false)
	select {
	case result := <-d.rendered:
		if result.err != nil {
			t.Fatal(result.err)
		}
		d.rendered <- result
		d.tick(time.Now(), func() error { return nil }, false)
		if d.phase != "" && d.phase != "chime" {
			t.Fatalf("unexpected final phase %s", d.phase)
		}
		t.Logf("real answer drained in %v at %.1fx", time.Since(start), float64(fixture.Packet.Data.RateTenths)/10)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
}
