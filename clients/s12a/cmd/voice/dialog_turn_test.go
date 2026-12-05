package main

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestS12AHandoffUsesFirmwareDialogID(t *testing.T) {
	d := modelDialog{nativeTurn: "mine"}
	for _, step := range []struct {
		label string
		quiet bool
	}{
		{"SpeechSynthesizer.SpeakStarted", false}, {"SpeechSynthesizer.Speak", false}, {"Dialog.Finish", false}, {"SpeechSynthesizer.SpeakFinished", true},
	} {
		ns, name, _ := strings.Cut(step.label, ".")
		line := []byte(`{"header":{"namespace":"` + ns + `","name":"` + name + `","dialog_id":"mine","id":"instruction"},"payload":{"text":"native"}}`)
		m, _ := parseS12A(line)
		if m.DialogID != "mine" {
			t.Fatal("lost dialog ID", step.label)
		}
		d.trackFirmware(m)
		d.trackFirmware(message{Kind: "playback", Text: "tts-end", DialogID: "other"})
		if d.nativeFinished() != step.quiet {
			t.Fatal(step.label, d.nativeFinished())
		}
	}
	d.trackFirmware(message{Kind: "playback", Text: "preview-start", DialogID: "mine"})
	d.trackFirmware(message{Kind: "playback", Text: "preview-end", DialogID: "other"})
	if d.nativeFinished() {
		t.Fatal("foreign player released the skill")
	}
	d.trackFirmware(message{Kind: "playback", Text: "preview-end", DialogID: "mine"})
	if !d.nativeFinished() {
		t.Fatal("matching skill did not drain")
	}
}

func TestNativePlayerGroupOutlastsChimeTimeout(t *testing.T) {
	const id = "784c3bfb1d8584b6ddba65cd9638ba7a"
	start := time.Now()
	d := modelDialog{nativeTurn: id, audio: &dialogAudio{}}
	d.phase, d.next, d.until = "chime", start, start.Add(12*time.Second)
	d.trackFirmware(message{Kind: "speak", DialogID: id})
	d.trackFirmware(message{Kind: "finish", DialogID: id})
	group := func(turn, action string) {
		line := "S12A mediaplayer[1463]: next_command start,prev_item->dialog_id is " + turn + ", prev_item->media_src is , prev_item->play_action is alarm" + action + ",prev_item->action_src is ,"
		m := playerGroupLine.FindStringSubmatch(line)
		if m == nil {
			t.Fatal(line)
		}
		d.trackFirmware(message{Kind: "player-group", DialogID: m[1], Text: m[2]})
	}
	group(id, "start")
	d.trackFirmware(message{Kind: "playback", Text: "tts-start", DialogID: id})
	d.trackFirmware(message{Kind: "playback", Text: "tts-end", DialogID: id})
	group("342cde8aa8bcc2c37a8200d419d09496", "stop")
	d.tick(start.Add(16*time.Second), func() error { t.Fatal("released during playback"); return nil }, false)
	if d.phase != "chime" || d.nativeFinished() {
		t.Fatal("lost active turn or accepted early finish")
	}
	group(id, "stop")
	if !d.nativeFinished() {
		t.Fatal("missed matching group completion")
	}
	group(id, "start")
	d.tick(start.Add(91*time.Second), nil, false)
	if d.phase != "" {
		t.Fatal("lost completion must still time out")
	}
}

func TestS12AFollowupRejectsEarlierRecognition(t *testing.T) {
	d := modelDialog{phase: "cue"}
	partial, _ := parseS12A([]byte(`{"header":{"namespace":"SpeechRecognizer","name":"RecognizeResult","dialog_id":"echo"},"payload":{"is_final":false}}`))
	if partial.Kind != "partial" {
		t.Fatal(partial)
	}
	d.trackFirmware(partial)
	d.phase = "listen"
	d.listenEpoch++
	for _, tc := range []struct {
		id     string
		accept bool
	}{{"echo", false}, {"user", true}, {"user", false}, {"", false}} {
		m := message{Kind: "query", Text: "为什么", DialogID: tc.id}
		d.trackFirmware(m)
		if d.acceptQuery(m) != tc.accept {
			t.Fatal(tc)
		}
	}
	for _, word := range []string{"召唤 DeepSeek", "召唤深度求索", "召唤 ChatGPT"} {
		if route, _ := parseSummon(word); route == "" {
			t.Fatal(word)
		}
	}
	begin, _ := parseS12A([]byte(`{"header":{"namespace":"SpeechRecognizer","name":"Recognize","id":"during-output"}}`))
	d.phase = "render"
	d.trackFirmware(begin)
	d.reset()
	m := message{Kind: "query", Text: "召唤 ChatGPT", DialogID: "during-output"}
	d.trackFirmware(m)
	if d.acceptQuery(m) {
		t.Fatal("late echo started a new model turn")
	}
}

func TestS12APromptAndBellDrainBeforeMicrophone(t *testing.T) {
	for _, tc := range []struct {
		phase, active string
		failed        bool
	}{{"initial", "welcome", false}, {"chime", "cue", false}, {"chime", "cue", true}} {
		now := time.Now()
		audio := &dialogAudio{voice: new(testMixerControl), notify: new(testMixerControl), readGain: stereoGain}
		if err := audio.acquire(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = audio.restore() })
		d := modelDialog{audio: audio, ctx: context.Background(), rendered: make(chan renderedPart, 1), phase: tc.phase, nativeTurn: "turn", until: now.Add(time.Minute)}
		wakes := 0
		d.wake = func() error { wakes++; return nil }
		gate := func() error { return nil }
		done := make(chan struct{})
		play := func() error {
			<-done
			if tc.failed {
				return errors.New("speaker error")
			}
			return nil
		}
		d.cue = func(context.Context, string) error { return play() }
		d.render = func(_ context.Context, text, config string) error {
			if text != "请说" || config != audio.config {
				return errors.New("unexpected prompt")
			}
			return play()
		}
		d.tick(now, gate, false)
		if tc.phase == "chime" {
			if d.phase != tc.phase {
				t.Fatal("chime before native finish")
			}
			d.trackFirmware(message{Kind: "finish", DialogID: "turn"})
			d.tick(now, gate, false)
		}
		if d.phase != tc.active || wakes != 0 {
			t.Fatal("mic during playback", d.phase, wakes)
		}
		d.rendered <- renderedPart{seq: d.generation - 1}
		d.tick(now, gate, false)
		if wakes != 0 || d.phase != tc.active {
			t.Fatal("stale playback accepted")
		}
		close(done)
		select {
		case r := <-d.rendered:
			d.rendered <- r
		case <-time.After(time.Second):
			t.Fatal("playback stalled")
		}
		d.tick(now, gate, false)
		if tc.failed {
			if wakes != 0 || d.phase != "" {
				t.Fatal("opened after failed cue")
			}
		} else if wakes != 1 || d.phase != "listen" {
			t.Fatal("missing handoff")
		}
	}
	if pcm := dialogCuePCM(); len(pcm) != 8400 || pcm[0] != 0 || pcm[len(pcm)-1] != 0 {
		t.Fatal("invalid bell")
	}
}
