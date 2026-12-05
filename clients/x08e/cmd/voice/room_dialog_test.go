package main

import (
	"testing"
	"time"
)

func TestRoomNativeReplyMustActuallyEnd(t *testing.T) {
	now := time.Now()
	d := modelDialog{phase: "initial", nativeGate: nativeReplyGate{id: "summon", deadline: now.Add(time.Minute)}}
	d.nativeGate.instruction("room-speak", "summon")
	d.event("playback", "tts-start", now)
	d.nativeGate.instruction("room-finish", "summon")
	d.roomGateTick(now.Add(1400 * time.Millisecond))
	if d.nativeGate.id == "" {
		t.Fatal("released at the old timer while Xiaomi was still talking")
	}
	d.event("playback", "tts-end", now.Add(4*time.Second))
	d.roomGateTick(now.Add(4 * time.Second))
	if d.nativeGate.id != "" || d.phase != "initial" {
		t.Fatal("did not release after matching playback end")
	}
	g := nativeReplyGate{id: "next"}
	g.instruction("room-finish", "other")
	if g.quiet() {
		t.Fatal("another turn released the gate")
	}
	g.instruction("room-finish", "next")
	if !g.quiet() {
		t.Fatal("a confirmed silent turn should release")
	}
}
func TestRoomWelcomeChimeAndFinalStatement(t *testing.T) {
	now := time.Now()
	d := modelDialog{cfg: localSettings{Model: "X08E"}, phase: "welcome", expected: "请说你的问题。"}
	d.event("speak", "小爱在说话", now)
	d.event("playback", "tts-start", now)
	d.event("playback", "tts-end", now)
	if d.phase != "welcome" {
		t.Fatal("wrong prompt opened microphone")
	}
	d.event("speak", d.expected, now)
	d.event("playback", "tts-start", now)
	if d.phase != "welcome" {
		t.Fatal("microphone opened during welcome")
	}
	d.event("playback", "tts-end", now)
	if d.phase != "open" {
		t.Fatal("completed welcome did not hand off")
	}
	d.phase = "speech"
	d.ask = true
	d.chunks = []string{"前半句。", "你喜欢哪一种？"}
	d.expected = d.chunks[0]
	d.event("speak", d.expected, now)
	d.event("playback", "tts-start", now)
	d.event("playback", "tts-end", now)
	if d.phase != "next" {
		t.Fatal("cued on an intermediate chunk")
	}
	d.phase = "speech"
	d.expected = d.chunks[1]
	d.event("speak", d.expected, now)
	d.event("playback", "tts-start", now)
	d.event("playback", "tts-end", now)
	if d.phase != "chime" {
		t.Fatal("missing cue after final question")
	}
	d.phase = "cue"
	d.cueTicket = "12"
	d.cueResult("11 ok", now)
	if d.phase != "cue" {
		t.Fatal("stale cue acknowledged")
	}
	d.cueResult("12 ok", now)
	if d.phase != "open" {
		t.Fatal("cue should drain before opening microphone")
	}
	d.phase = "speech"
	d.expected = "这一轮结束。"
	d.index = 0
	d.chunks = []string{d.expected}
	d.ask = false
	d.event("speak", d.expected, now)
	d.event("playback", "tts-start", now)
	d.event("playback", "tts-end", now)
	if d.phase != "" {
		t.Fatal("a statement reopened the microphone")
	}
}
func TestRoomLateASRAndFailedChime(t *testing.T) {
	d := modelDialog{phase: "welcome"}
	if d.allowCapture("echo") {
		t.Fatal("accepted ASR during prompt")
	}
	d.phase = "listen"
	if d.allowCapture("echo") || !d.allowCapture("user") {
		t.Fatal("wrong ASR sequence accepted")
	}
	d.phase = "cue"
	d.cueTicket = "ab"
	d.cueResult("ab failed", time.Now())
	if d.phase != "" {
		t.Fatal("failed cue opened mic")
	}
	for _, v := range []string{"召唤DeepSeek", "召唤大模型", "召唤 ChatGPT"} {
		if route, _ := parseSummon(v); route == "" {
			t.Fatal(v)
		}
	}
}
