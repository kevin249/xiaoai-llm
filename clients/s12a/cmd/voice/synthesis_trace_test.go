package main

import "testing"

func TestRecoveryRequiresThisSynthesisRequest(t *testing.T) {
	const mine = "0123456789abcdef0123456789abcdef"
	const other = "1123456789abcdef0123456789abcdef"
	trace := synthesisTrace{caller: "xs-own"}
	finish := func(id string) []byte {
		return []byte(`{"header":{"dialog_id":"` + id + `","namespace":"SpeechSynthesizer","name":"FinishSpeakStream"}}`)
	}
	line := func(caller, id string) []byte {
		return []byte("[usock::comm]:dialog id: " + id + ", identifier: 1-2, caller: " + caller + ", bypass: ")
	}
	trace.systemLine(line("xs-own-other", other))
	trace.instructionLine(finish(other))
	if trace.dialog != "" || trace.finished {
		t.Fatal("accepted a different request")
	}
	trace.instructionLine(finish(mine))
	trace.systemLine(line("xs-own", mine))
	trace.systemLine([]byte("ai service dialog id: " + other + ", tts_play: 0!"))
	if trace.dialog != mine || !trace.finished || trace.saved {
		t.Fatal("misattributed concurrent completion")
	}
	trace.systemLine([]byte("ai service dialog id: " + mine + ", tts_play: 0!"))
	if !trace.saved {
		t.Fatal("lost matching file completion")
	}
}
