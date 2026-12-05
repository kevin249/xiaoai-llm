package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
)

var synthesisRequest = regexp.MustCompile(`\[usock::comm\]:dialog id: ([0-9a-f]{32}), identifier: [^,]+, caller: ([^,]+),`)

type synthesisTrace struct {
	caller, dialog       string
	system, instructions logCursor
	finished, saved      bool
	earlyFinishes        map[string]bool
	lastSize             int64
}

func (t *synthesisTrace) poll() {
	t.system.poll("/var/log/messages", t.systemLine)
	t.instructions.poll(instructionLog, t.instructionLine)
}

func (t *synthesisTrace) systemLine(line []byte) {
	if t.dialog == "" {
		if bytes.Contains(line, []byte(t.caller)) {
			m := synthesisRequest.FindSubmatch(line)
			if m != nil && string(m[2]) == t.caller {
				t.dialog = string(m[1])
				t.finished = t.earlyFinishes[t.dialog]
			}
		}
		return
	}
	if bytes.Contains(line, []byte("ai service dialog id: "+t.dialog+", tts_play: 0!")) {
		t.saved = true
	}
}

func (t *synthesisTrace) instructionLine(line []byte) {
	if !bytes.Contains(line, []byte("FinishSpeakStream")) {
		return
	}
	var ev struct {
		Header struct {
			Dialog          string `json:"dialog_id"`
			Namespace, Name string
		}
	}
	if json.Unmarshal(line, &ev) == nil && ev.Header.Dialog != "" && ev.Header.Namespace == "SpeechSynthesizer" && ev.Header.Name == "FinishSpeakStream" {
		if t.dialog == "" {
			if t.earlyFinishes == nil {
				t.earlyFinishes = make(map[string]bool)
			}
			t.earlyFinishes[ev.Header.Dialog] = true
		} else if ev.Header.Dialog == t.dialog {
			t.finished = true
		}
	}
}

func (t *synthesisTrace) completedFile() *os.File {
	if !t.finished || !t.saved || t.dialog == "" {
		return nil
	}
	paths, _ := filepath.Glob("/tmp/tts/tts_" + t.dialog + "_*.mp3")
	if len(paths) != 1 {
		return nil
	}
	p := paths[0]
	st, err := os.Lstat(p)
	if err != nil || !st.Mode().IsRegular() || st.Size() < 12 {
		return nil
	}
	if t.lastSize != st.Size() {
		t.lastSize = st.Size()
		return nil
	}
	f, err := os.Open(p)
	if err != nil {
		return nil
	}
	_ = os.Remove(p)
	return f
}
