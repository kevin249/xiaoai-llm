package main

import (
	"os"
	"os/exec"
	"testing"
	"time"
)

func TestModelAndTitle(t *testing.T) {
	for phrase, want := range map[string]string{"召唤ChatGPT": "chatgpt", "召唤大模型": "deepseek"} {
		if route, question := parseSummon(phrase + "，什么是潮汐"); route != want || question != "什么是潮汐" {
			t.Fatalf("unexpected route %q or question %q", route, question)
		}
	}
	var wait songTitleWait
	now := time.Unix(100, 0)
	wait.begin(now)
	if wait.until.Sub(now) != 15*time.Second {
		t.Fatal("unexpected title window")
	}
	if artist, title := modelTurnSong(pendingTitleQuery("风的来信"), true, false); artist != "" || title != "风的来信" {
		t.Fatalf("split a complete title: %q %q", artist, title)
	}
	if _, title := modelTurnSong("播放这个词是什么意思", true, true); title != "" {
		t.Fatal("ordinary model turn routed to music")
	}
	if roomMusicStop("关闭") == "" {
		t.Fatal("close command was missed")
	}
}

func TestConfiguredPeer(t *testing.T) {
	// Peer patterns are compiled at process start, just as they are on the speaker.
	if os.Getenv("XIAOSEEK_ROUTING_FIXTURE") == "" {
		t.Setenv("XIAOSEEK_ROUTING_FIXTURE", "1")
		for _, name := range []string{"展厅", ""} {
			t.Setenv("XIAOSEEK_PEER_ROOM", name)
			cmd := exec.Command(os.Args[0], "-test.run=^TestConfiguredPeer$")
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("peer %q: %s (%v)", name, out, err)
			}
		}
		return
	}
	if os.Getenv("XIAOSEEK_PEER_ROOM") == "" {
		if got := peerMusicRequest("让展厅播放风的来信", false); got.kind != "" {
			t.Fatalf("unconfigured peer accepted: %+v", got)
		}
		return
	}
	if got := peerMusicRequest("让展厅播放", false); got.kind != "peer_title_wait" {
		t.Fatalf("missing wait: %+v", got)
	}
	if got := peerMusicRequest("风的来信", true); got.kind != "peer_music" || got.title != "风的来信" {
		t.Fatalf("incorrect target or title: %+v", got)
	}
	if got := peerMusicRequest("关闭展厅的音乐", false); got.kind != "peer_stop" {
		t.Fatalf("missing peer stop: %+v", got)
	}
	if got := peerMusicRequest("展厅播放的是哪一首", false); got.kind != "" {
		t.Fatalf("question routed to music: %+v", got)
	}
}
