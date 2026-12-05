package main

import (
	"testing"
	"time"
)

// Replay the observed X08E ordering. The timestamps are offsets from the
// recognizer final; the identifiers and spoken text here are test values.
func TestRoomReversedNativeEvents(t *testing.T) {
	origin := time.Unix(0, 0)
	d := modelDialog{phase: "initial", nativeGate: nativeReplyGate{id: "1234", deadline: origin.Add(12 * time.Second)}}
	kind, id := roomInstruction("D/MICO.speech( 1066): [AIVS-GlobalThread-core-37] onPlayStart=1234")
	if kind != "room-player" || id != "1234" {
		t.Fatal("missed tagged player start")
	}
	d.playerStart(id)
	d.event("playback", "tts-start", origin.Add(488*time.Millisecond))
	d.nativeGate.instruction("room-speak", id)
	d.nativeGate.instruction("room-finish", id)
	d.roomGateTick(origin.Add(time.Second))
	if d.nativeGate.id == "" {
		t.Fatal("gate released before the sound drained")
	}
	d.event("playback", "tts-end", origin.Add(4063*time.Millisecond))
	d.roomGateTick(origin.Add(4100 * time.Millisecond))
	if d.nativeGate.id != "" || d.phase != "initial" {
		t.Fatal("failed to release at the true end")
	}
}
func TestRoomReversedWelcomeAndReply(t *testing.T) {
	now := time.Now()
	for _, phase := range []string{"welcome", "speech"} {
		d := modelDialog{phase: phase, expected: "请回答。", chunks: []string{"请回答。"}, ask: true, cfg: localSettings{Model: "X08E"}}
		d.playerID = "first"
		d.event("playback", "tts-start", now)
		d.speakID = "second"
		d.event("speak", d.expected, now)
		d.event("playback", "tts-end", now)
		if d.phase != phase {
			t.Fatal("accepted foreign playback")
		}
		d.playerID = "second"
		d.event("playback", "tts-start", now)
		d.speakID = "second"
		d.event("speak", d.expected, now)
		if d.phase != phase {
			t.Fatal("advanced before sound ended")
		}
		d.event("playback", "tts-end", now)
		if phase == "welcome" && d.phase != "open" || phase == "speech" && d.phase != "chime" {
			t.Fatal(phase, d.phase)
		}
	}
}
func TestRoomFailureActuallyReleasesAudio(t *testing.T) {
	now := time.Now()
	d := modelDialog{phase: "waiting", roomPlaying: true, cfg: localSettings{Model: "X08E"}, nativeGate: nativeReplyGate{id: "expired", deadline: now}}
	count := 0
	d.tick(now, func() error { count++; return nil }, false)
	if count != 1 || d.phase != "" || d.roomPlaying || d.nativeGate.id != "" {
		t.Fatal("audio survived the timeout")
	}
	d.receive(modelDelivery{Message: "late"}, now, false)
	if d.phase != "" {
		t.Fatal("abandoned turn resumed")
	}
}
func TestRoomSecondWakeInterruptsOnlyMutedTurn(t *testing.T) {
	for _, line := range []string{"[AsrTtsCard] onWakeupWithoutSound", "[AsrTtsCard] onWakeup, isVoiceWakeup=true, mute=false"} {
		k, _ := roomInstruction("D/MICO.speech( 1066): [mico_work_handler_thread] " + line)
		if k != "room-wake" {
			t.Fatal("missed wake callback")
		}
	}
	d := modelDialog{phase: "initial", roomPlaying: true, nativeGate: nativeReplyGate{id: "old"}}
	if !d.interruptMute() || d.phase != "" || d.nativeGate.id != "" || d.roomPlaying {
		t.Fatal("second wake kept mute")
	}
	d.phase = "listen"
	if d.interruptMute() || d.phase != "listen" {
		t.Fatal("normal microphone handoff was cancelled")
	}
}

func TestRoomNativeAnswerAcceptsFollowupOnPhysicalWake(t *testing.T) {
	now := time.Now()
	d := modelDialog{phase: "speech", conversation: "original", agent: "chatgpt", expected: "上一轮回答"}
	d.interruptAnswer(now, false)
	if d.phase != "speech" {
		t.Fatal("silent microphone event interrupted native playback")
	}
	d.interruptAnswer(now, true)
	if d.conversation != "original" || d.agent != "chatgpt" || !d.allowCapture("next-utterance") {
		t.Fatal("physical wake did not prepare a follow-up in the original conversation")
	}
}
