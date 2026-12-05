package main

import (
	"bytes"
	"context"
	"encoding/json"
	"github.com/gorilla/websocket"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func speechLine(id, text string, final bool) string {
	b, _ := json.Marshal(object{"header": object{"namespace": "SpeechRecognizer", "name": "RecognizeResult", "dialog_id": id}, "payload": object{"is_final": final, "results": []object{{"text": text}}}})
	return string(b)
}

func TestS12AFinalAndRotation(t *testing.T) {
	path := filepath.Join(t.TempDir(), "instruction.log")
	write := func(s string, appendMode bool) {
		flags := os.O_WRONLY | os.O_CREATE | os.O_TRUNC
		if appendMode {
			flags = os.O_WRONLY | os.O_APPEND
		}
		f, e := os.OpenFile(path, flags, 0600)
		if e != nil {
			t.Fatal(e)
		}
		if _, e = f.WriteString(s); e != nil {
			t.Fatal(e)
		}
		f.Close()
	}
	var got []string
	var c logCursor
	read := func() {
		c.poll(path, func(line []byte) {
			m, _ := parseS12A(line)
			if m.Kind == "query" {
				got = append(got, m.Text)
			}
		})
	}
	write(speechLine("old", "开灯", true)+"\n", false)
	read()
	write(speechLine("a", "部分", false)+"\n"+speechLine("a", "完整", true), true)
	read()
	if len(got) != 0 {
		t.Fatal("replayed history, partial ASR or partial line")
	}
	write("\n", true)
	read()
	write(speechLine("b", "截断重写", true)+"\n", false)
	read()
	os.Rename(path, path+".1")
	write(speechLine("c", "轮转", true)+"\n", false)
	read()
	if strings.Join(got, ",") != "完整,截断重写,轮转" {
		t.Fatal(got)
	}
}

type testGate struct{}

func (testGate) Mute() error        { return nil }
func (testGate) Restore() error     { return nil }
func (testGate) start(string) error { return nil }
func (testGate) stop()              {}

func TestS12ASessionToWebhook(t *testing.T) {
	got := make(chan map[string]string, 16)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var m map[string]string
		if err := json.NewDecoder(r.Body).Decode(&m); err != nil {
			t.Error(err)
		}
		got <- m
		w.WriteHeader(200)
	}))
	defer srv.Close()
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	events := make(chan message, 20)
	done := make(chan struct{})
	go func() {
		runSession(ctx, events, srv.URL, t.TempDir(), testGate{}, testGate{}, true, s12aNativeCommand, "客厅")
		close(done)
	}()
	query := func(q string) { events <- message{Kind: "query", Text: q} }
	expect := func(kind, txt string) map[string]string {
		t.Helper()
		select {
		case m := <-got:
			if m["kind"] != kind || m["text"] != txt {
				t.Fatalf("expected %s %s got %v", kind, txt, m)
			}
			return m
		case <-time.After(3 * time.Second):
			t.Fatal("no " + kind)
		}
		return nil
	}
	query("召唤ChatGPT，解释月食")
	if m := expect("summon", "解释月食"); m["route"] != "chatgpt" {
		t.Fatal(m)
	}
	query("召唤ChatGPT，解释月食")
	events <- message{Kind: "speak", Text: "还有问题么"}
	query("为什么")
	expect("question", "为什么")
	events <- message{Kind: "speak", Text: "还有问题么"}
	query("关闭客厅灯")
	query("让客厅的音箱播放听妈妈的话")
	expect("peer_music", "听妈妈的话")
	query("播放")
	expect("song_title_listen", "")
	query("听妈妈的话")
	m := expect("music", "听妈妈的话")
	if len(m["request_id"]) != 16 {
		t.Fatal(m)
	}
	query("关闭")
	expect("close_room_session", "关闭")
	stop()
	<-done
}

func TestS12AMixerAndPlayerFormats(t *testing.T) {
	for _, tc := range []struct {
		text string
		want masterLevels
	}{
		{"  Mono: 107 [42%]", masterLevels{107, 107}},
		{"  Mono: Playback 107 [42%]", masterLevels{107, 107}},
		{"  Front Left: 182 [81%] [-9.00dB]\n  Front Right: 160 [71%]", masterLevels{182, 160}},
	} {
		got, err := parseMaster([]byte(tc.text))
		if err != nil || got != tc.want {
			t.Fatalf("parse %q: %v, %v", tc.text, got, err)
		}
		back, err := savedLevels(got.argument())
		if err != nil || back != got {
			t.Fatalf("restore %v: %v, %v", got, back, err)
		}
	}
	if _, err := parseMaster([]byte("Front Left: 182 [81%]")); err == nil {
		t.Fatal("partial stereo level accepted")
	}
	for _, raw := range []string{`{"info":"{\"status\":1}"}`, `{"info":{"status":1}}`, `{"status":1}`} {
		n, ok := decodePlayStatus([]byte(raw))
		if !ok || n != 1 {
			t.Fatal(raw)
		}
	}
	if _, ok := decodePlayStatus([]byte(`{"code":1}`)); ok {
		t.Fatal("error treated as idle")
	}
}

func TestS12ASendspinHandshake(t *testing.T) {
	done := make(chan bool, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		up := websocket.Upgrader{}
		ws, err := up.Upgrade(w, r, nil)
		if err != nil {
			done <- false
			return
		}
		defer ws.Close()
		ws.SetReadDeadline(time.Now().Add(3 * time.Second))
		var hello struct {
			Type    string
			Payload struct {
				ID string `json:"client_id"`
			}
		}
		if ws.ReadJSON(&hello) != nil || hello.Type != "client/hello" || hello.Payload.ID != "test-s12a" {
			done <- false
			return
		}
		ws.WriteJSON(object{"type": "server/command", "payload": object{"player": object{"volume": 37, "mute": true}}})
		var state struct {
			Type    string
			Payload struct {
				Player struct {
					Volume int
					Muted  bool
				}
			}
		}
		done <- ws.ReadJSON(&state) == nil && state.Type == "client/state" && state.Payload.Player.Volume == 37 && state.Payload.Player.Muted
	}))
	defer srv.Close()
	sendspinSession(context.Background(), speakerConfig{Sendspin: "ws" + strings.TrimPrefix(srv.URL, "http"), PlayerID: "test-s12a"}, func(message) {})
	if !<-done {
		t.Fatal("Sendspin handshake or volume state")
	}
}

func TestS12APCMOutput(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "output")
	sink := filepath.Join(dir, "aplay")
	t.Setenv("S12A_TEST_PCM", target)
	if err := os.WriteFile(sink, []byte("#!/bin/sh\ncat > \"$S12A_TEST_PCM\"\n"), 0700); err != nil {
		t.Fatal(err)
	}
	var offset atomic.Int64
	var syncOK, muted atomic.Bool
	var gain atomic.Int32
	gain.Store(50)
	stream := &audioStream{packets: make(chan packet, 1)}
	stream.packets <- packet{0, []byte{4, 0, 252, 255}}
	stream.size.Store(4)
	close(stream.packets)
	var events []message
	err := writePCM(context.Background(), sink, stream, &offset, &syncOK, &gain, &muted, func() int64 { return 0 }, func(m message) { events = append(events, m) })
	if err != nil {
		t.Fatal(err)
	}
	result, err := os.ReadFile(target)
	if err != nil || !bytes.Equal(result, []byte{2, 0, 254, 255}) || len(events) != 1 || events[0].Text != "pcm" {
		t.Fatalf("PCM samples %v events %v err %v", result, events, err)
	}
}
