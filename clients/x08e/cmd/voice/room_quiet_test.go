package main

import (
	"testing"
	"time"
)

func TestRoomShortWelcomeWaitsForActualInterruption(t *testing.T) {
	if roomWelcome != "请说" {
		t.Fatal(roomWelcome)
	}
	for _, route := range []string{"deepseek", "chatgpt"} {
		now := time.Now()
		d := modelDialog{cfg: localSettings{Model: "X08E"}, phase: "initial", agent: route,
			nativeGate: nativeReplyGate{id: "this", deadline: now.Add(12 * time.Second)}}
		d.playerStart("this")
		d.nativeGate.instruction("room-speak", "this")
		d.nativeGate.instruction("room-finish", "this")
		if d.takeQuietRequest() != "" {
			t.Fatal("attempted to stop unconfirmed playback")
		}
		d.event("playback", "tts-start", now)
		if d.takeQuietRequest() != "this" || d.takeQuietRequest() != "" {
			t.Fatal("interruption must be sent exactly once")
		}
		d.quietEvent("room-quiet-returned", "other")
		if d.nativeGate.cutDispatched {
			t.Fatal("stale command return")
		}
		d.quietEvent("room-quiet-returned", "this")
		d.roomGateTick(now)
		if d.nativeGate.id == "" || !d.roomPlaying {
			t.Fatal("command acknowledgement alone released the volume")
		}
		// Streaming the last bytes is not the physical end of the sound.
		if k, _ := roomInstruction("D/MICO.speech( 1066): [AIVS] onPlayFinish"); k != "" {
			t.Fatal("network completion used as audio completion")
		}
		k, _ := roomInstruction("I/MICO.player( 1066): [mico_work_handler_thread] [TtsPcmPlayer]: stopPlayer: pause audio player success!")
		if k != "room-player-stopped" {
			t.Fatal(k)
		}
		d.quietEvent(k, "")
		d.roomGateTick(now.Add(time.Second))
		if d.phase != "initial" || d.nativeGate.id != "" || d.roomPlaying {
			t.Fatal("did not hand off to the short welcome")
		}
	}
}

func TestRoomCutOnlyTargetsSummonAndForeignAudioIsIgnored(t *testing.T) {
	d := modelDialog{cfg: localSettings{Model: "X08E"}, phase: "speech", roomPlaying: true, cardID: "a", playerID: "a", nativeGate: nativeReplyGate{id: "a", hasSpeech: true, started: true, terminal: true}}
	if d.takeQuietRequest() != "" {
		t.Fatal("interrupted a model answer")
	}
	d.phase = "initial"
	d.cardID = "other"
	if d.takeQuietRequest() != "" {
		t.Fatal("interrupted foreign playback")
	}
	d.cardID = "a"
	d.takeQuietRequest()
	d.playerID = "other"
	d.quietEvent("room-player-stopped", "")
	if d.nativeGate.ended {
		t.Fatal("foreign player released gate")
	}
	d.playerID = "a"
	d.event("playback", "tts-end", time.Now())
	if d.nativeGate.quiet() {
		t.Fatal("released with command still pending")
	}
	d.quietEvent("room-quiet-failed", "a")
	if !d.nativeGate.quiet() {
		t.Fatal("natural completion fallback failed")
	}
}
