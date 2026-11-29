package main

import (
	"testing"
	"time"
)

func TestSongTitlePause(t *testing.T) {
	start := time.Unix(100, 0)
	var wait songTitleWait
	wait.begin(start)
	if wait.wakeAt.Before(start) || !wait.wakeAt.Before(wait.until) || wait.until.Sub(start) != 15*time.Second {
		t.Fatal("invalid initial listening window")
	}
	wait.wakeAt = time.Time{} // First microphone request was sent.
	wait.noAudio(start.Add(7 * time.Second))
	if wait.wakeAt.IsZero() || !wait.wakeAt.Before(wait.until) {
		t.Fatal("silent recognition closed before the song title window ended")
	}
	wait.wakeAt = time.Time{}
	wait.noAudio(start.Add(15 * time.Second))
	if !wait.wakeAt.IsZero() {
		t.Fatal("expired wait reopened the microphone")
	}
	if songWords("小爱同学，请播放……") != "请播放" {
		t.Fatal("standalone play was not recognized")
	}
	for input, want := range map[string]string{
		"听妈妈的话": "播放听妈妈的话", "小爱同学，白日梦蓝。": "播放白日梦蓝",
		"播放晴天": "播放晴天", "关闭": "关闭", "召唤ChatGPT": "召唤ChatGPT",
		"取消": "取消", "打开客厅灯": "打开客厅灯",
	} {
		if got := pendingTitleQuery(input); got != want {
			t.Errorf("%q became %q, want %q", input, got, want)
		}
	}
	_, title := parseSongForSpeaker("播放，听妈妈的话", true)
	if title != "听妈妈的话" {
		t.Fatal(title)
	}
}

func TestRoomMusicStop(t *testing.T) {
	for _, s := range []string{"关闭", "小爱同学，关闭。", "停止播放", "关掉音乐"} {
		if roomMusicStop(s) == "" {
			t.Errorf("missed stop: %s", s)
		}
	}
	for _, s := range []string{"关闭客厅灯", "播放关闭", "怎么关闭音乐", "退出当前对话", ""} {
		if roomMusicStop(s) != "" {
			t.Errorf("unexpected stop: %s", s)
		}
	}
}

func TestX08EFullSongTitle(t *testing.T) {
	for _, tc := range []struct{ query, artist, title string }{
		{"播放听妈妈的话", "", "听妈妈的话"},
		{"小爱同学，播放《听妈妈的话》", "", "听妈妈的话"},
		{"播放周杰伦的听妈妈的话", "", "周杰伦的听妈妈的话"},
		{"播放周杰伦的《听妈妈的话》", "周杰伦", "听妈妈的话"},
		{"播放下一首", "", ""},
	} {
		a, title := parseSongForSpeaker(tc.query, true)
		if a != tc.artist || title != tc.title {
			t.Errorf("%s: %q %q", tc.query, a, title)
		}
	}
}

func TestX08EMissCannotUnmutePreviewOrOpenDialog(t *testing.T) {
	start := time.Unix(0, 0)
	h := musicHandoff{started: start}
	h.update(x08ePlaybackEvent("D/MICO.speech(1017): [DialogSpeechMode]: setDialogStatus.dialogContinue=true, reason=REASON_NONE"), start)
	h.update("preview-start", start.Add(3*time.Second))
	h.failed = true
	if h.ready(start.Add(time.Minute)) {
		t.Fatal("timeout allowed preview to leak")
	}
	h.update("preview-end", start.Add(61*time.Second))
	if h.ready(start.Add(62 * time.Second)) {
		t.Fatal("unmuted during open dialog")
	}
	h.update(x08ePlaybackEvent("D/MICO.speech(1017): [DialogSpeechMode]: setDialogStatus.dialogContinue=false, reason=REASON_EXIT_CMD"), start.Add(63*time.Second))
	if !h.ready(start.Add(64 * time.Second)) {
		t.Fatal("did not release after native stop and exit")
	}
	h.announcedSafe = true
	h.update("preview-start", start.Add(65*time.Second))
	if h.nativeQuiet(start.Add(66 * time.Second)) {
		t.Fatal("stale safe state after preview restarted")
	}
}

func TestX08EMusicWaitsForPreviewAndAnnouncement(t *testing.T) {
	start := time.Unix(0, 0)
	h := musicHandoff{started: start}
	// Order and relative times from the speaker's 白日梦蓝 playback.
	for _, e := range []struct {
		ms    int
		line  string
		pause bool
	}{
		{870, "D/MICO.speech(15281): [mico_work_handler_thread] [AsrTtsCard] onTtsPlayStart", false},
		{4851, "D/MICO.player(15281): [main] MusicAudioPlayer onStarted", true},
		{4890, "D/MICO.player(15281): [main] MusicAudioPlayer onStarted", false},
		{6538, "I/XiaoSeekX08E(28403): music PCM playing", false},
		{6552, "D/MICO.player(15281): [main] MusicAudioPlayer onPaused", false},
		{7077, "D/MICO.speech(15281): [mico_work_handler_thread] [AsrTtsCard] onTtsPlayEnd", false},
	} {
		now := start.Add(time.Duration(e.ms) * time.Millisecond)
		if h.ready(now) {
			t.Fatalf("premature release at %d", e.ms)
		}
		event := x08ePlaybackEvent(e.line)
		if event == "" || h.update(event, now) != e.pause {
			t.Fatalf("unexpected event at %d", e.ms)
		}
	}
	if !h.ready(start.Add(7400 * time.Millisecond)) {
		t.Fatal("normal handoff never released")
	}
}

func TestX08EMusicCachedTrackAndNoPreview(t *testing.T) {
	start := time.Unix(0, 0)
	h := musicHandoff{started: start}
	if h.ready(start.Add(8 * time.Second)) {
		t.Fatal("release without speaker output")
	}
	h.update("pcm", start.Add(time.Second))
	if h.ready(start.Add(2*time.Second)) || !h.ready(start.Add(6*time.Second)) {
		t.Fatal("incorrect late-preview window")
	}
}
