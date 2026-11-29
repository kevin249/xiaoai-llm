// Public adaptation: configurable room routing and deployment-neutral packaging.
package main

import (
	"strings"
	"time"
)

// The native client ends a silent recognition turn after roughly seven seconds.
// Reopen only after a no-audio timeout, so a person speaking is never interrupted.
type songTitleWait struct {
	until, wakeAt time.Time
	peer          bool
}

func (w *songTitleWait) begin(now time.Time) {
	w.peer = false
	w.until = now.Add(15 * time.Second)
	w.wakeAt = now.Add(350 * time.Millisecond)
}

func (w *songTitleWait) noAudio(now time.Time) {
	if now.Add(time.Second).Before(w.until) && w.wakeAt.IsZero() {
		w.wakeAt = now.Add(200 * time.Millisecond)
	}
}

func songWords(q string) string {
	q = strings.Trim(q, " \t　，,。？！?!…")
	return strings.TrimLeft(strings.TrimPrefix(q, "小爱同学"), " \t　，,。:：？！?!")
}

// A question in an open model turn must not enter the room's song lookup.
func modelTurnSong(q string, fullTitle, modelListening bool) (string, string) {
	if modelListening {
		return "", ""
	}
	return parseSongForSpeaker(q, fullTitle)
}

// End the delayed-resume guard only for a deliberate new playback command.
func explicitPlayback(q string) bool {
	words := songWords(q)
	switch words {
	case "继续播放", "恢复播放", "继续放歌", "继续播放音乐", "下一首", "上一首":
		return true
	}
	for _, prefix := range []string{"播放", "请播放", "放一首", "放首", "来一首", "来首", "听一首", "请放一首", "帮我播放", "我想听"} {
		if strings.HasPrefix(words, prefix) {
			return true
		}
	}
	return false
}

func pendingTitleQuery(q string) string {
	words := songWords(q)
	if words == "" || roomMusicStop(q) != "" {
		return q
	}
	if route, _ := parseSummon(q); route != "" {
		return q
	}
	for _, prefix := range []string{"播放", "请播放", "打开", "关闭", "关掉", "暂停", "停止", "调高", "调低", "取消", "退出", "不用了", "算了"} {
		if strings.HasPrefix(words, prefix) {
			return q
		}
	}
	return "播放" + words
}

func roomMusicStop(text string) string {
	text = strings.Trim(text, " \t　，,。？！?!")
	text = strings.TrimLeft(strings.TrimPrefix(text, "小爱同学"), " \t　，,。:：？！?!")
	switch text {
	case "关闭", "关闭音乐", "停止播放", "停止音乐", "关掉音乐", "关音乐", "别放了":
		return text
	}
	return ""
}

// The native client uses separate players for the membership announcement and the preview.
func lx04PlaybackEvent(line string) string {
	switch {
	case strings.Contains(line, "/MICO.cap(") && strings.Contains(line, `"name":"TruncationNotification"`) &&
		strings.Contains(line, `"received_bytes":0,`) && strings.Contains(line, "asr response truncated since timeout triggered"):
		return "asr-silence"
	case strings.Contains(line, "/MICO.speech(") && strings.Contains(line, "setDialogStatus.dialogContinue=true"):
		return "dialog-open"
	case strings.Contains(line, "/MICO.speech(") && strings.Contains(line, "setDialogStatus.dialogContinue=false"):
		return "dialog-closed"
	case strings.Contains(line, "/XiaoSeekLX04(") && strings.HasSuffix(line, ": music PCM playing"):
		return "pcm"
	case strings.Contains(line, "/MICO.player(") && strings.HasSuffix(line, "MusicAudioPlayer onStarted"):
		return "preview-start"
	case strings.Contains(line, "/MICO.player(") && (strings.HasSuffix(line, "MusicAudioPlayer onPaused") ||
		strings.HasSuffix(line, "MusicAudioPlayer onStopped") || strings.HasSuffix(line, "MusicAudioPlayer onComplete")):
		return "preview-end"
	case strings.Contains(line, "/MICO.speech(") && (strings.HasSuffix(line, " onTtsPlayStart") || strings.Contains(line, "[SpeechManager]:MSG_TTS_PLAY_START")):
		return "tts-start"
	case strings.Contains(line, "/MICO.speech(") && (strings.HasSuffix(line, " onTtsPlayEnd") || strings.Contains(line, "[SpeechManager]:MSG_TTS_PLAY_FINISH")):
		return "tts-end"
	}
	return ""
}

type musicHandoff struct {
	started, changed                        time.Time
	pcm, preview, speech, sawPreview        bool
	dialog, failed, announcedSafe, restored bool
	feedback                                bool
	lastPause, lastExit, watchUntil         time.Time
	exitAttempts                            int
}

func (h *musicHandoff) update(event string, now time.Time) (pauseNative bool) {
	if h.started.IsZero() {
		return false
	}
	switch event {
	case "dialog-open":
		if !h.dialog {
			h.lastExit = time.Time{}
			h.exitAttempts = 0
		}
		h.dialog = true
	case "dialog-closed":
		h.dialog = false
	case "pcm":
		h.pcm = true
	case "preview-start":
		pauseNative = !h.preview
		h.preview, h.sawPreview = true, true
	case "preview-end":
		h.preview = false
	case "tts-start":
		h.speech = true
	case "tts-end":
		h.speech = false
		h.feedback = false
	}
	h.changed = now
	return pauseNative
}

func (h musicHandoff) nativeQuiet(now time.Time) bool {
	if h.started.IsZero() || h.dialog || h.preview || (h.speech && !h.feedback) {
		return false
	}
	if h.feedback && h.announcedSafe {
		return true
	}
	// Allow a late native preview to start even if a cached HA track arrives first.
	return (h.sawPreview || now.Sub(h.started) >= 6*time.Second) && now.Sub(h.changed) >= 250*time.Millisecond
}

func (h musicHandoff) ready(now time.Time) bool {
	return (h.pcm || h.failed) && h.nativeQuiet(now)
}
