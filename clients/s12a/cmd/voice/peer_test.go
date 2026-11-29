package main

import "testing"

func TestPeerMusicRequest(t *testing.T) {
	for _, c := range []struct {
		text        string
		waiting     bool
		kind, title string
	}{
		{"让小卧室的音箱播放VIVA LA VIDA", false, "peer_music", "VIVA LA VIDA"},
		{"在小卧室的音箱上播放", false, "peer_title_wait", ""},
		{"播放", true, "peer_title_wait", ""},
		{"听妈妈的话", true, "peer_music", "听妈妈的话"},
		{"播放白日梦蓝", true, "peer_music", "白日梦蓝"},
		{"让小卧室的音箱播放 VIVA LA VIDA", true, "peer_music", "VIVA LA VIDA"},
		{"召唤大模型，让小卧室的音箱播放VIVA LA VIDA", false, "peer_music", "VIVA LA VIDA"},
		{"关闭小卧室音箱的音乐", false, "peer_stop", ""},
		{"让小卧室音箱停止播放", true, "peer_stop", ""},
		{"他还在播放", false, "", ""},
		{"在小卧室播放的是什么歌", false, "", ""},
		{"播放听妈妈的话", false, "", ""},
		{"关闭", true, "", ""},
		{"关闭卧室灯", true, "", ""},
		{"召唤ChatGPT", true, "", ""},
	} {
		got := newPeerRequest("小卧室")(c.text, c.waiting)
		if got.kind != c.kind || got.title != c.title {
			t.Errorf("%q waiting=%v: got %+v", c.text, c.waiting, got)
		}
	}
}

func TestSingleSpeakerDoesNotClaimPeerMusic(t *testing.T) {
	match := newPeerRequest("")
	for _, waiting := range []bool{false, true} {
		if got := match("让客厅的音箱播放听妈妈的话", waiting); got.kind != "" {
			t.Fatalf("single speaker unexpectedly routed %+v", got)
		}
	}
}
