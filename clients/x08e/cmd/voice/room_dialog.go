package main

import (
	"encoding/json"
	"fmt"
	"log"
	"strings"
	"time"
)

// The firmware may announce Dialog.Finish before its audio player has finished.
// Both events are needed on a spoken turn. Keep the gate tied to the ASR dialog ID.
const roomWelcome = "请说"

type nativeReplyGate struct {
	cutRequested, cutFailed, cutDispatched         bool
	id                                             string
	hasPlayer, hasSpeech, started, ended, terminal bool
	deadline                                       time.Time
}

func (g nativeReplyGate) quiet() bool {
	return g.terminal && (!g.hasPlayer && !g.hasSpeech || g.ended) && (!g.cutRequested || g.cutFailed || g.cutDispatched)
}
func (g *nativeReplyGate) instruction(kind, id string) {
	if id != g.id || id == "" {
		return
	}
	switch kind {
	case "room-speak":
		g.hasSpeech = true
		g.ended = false
	case "room-finish":
		g.terminal = true
	}
}
func (g *nativeReplyGate) playback(kind string) {
	if g.id == "" {
		return
	}
	switch kind {
	case "tts-start":
		g.started = true
	case "tts-end":
		if g.started {
			g.ended = true
			g.started = false
		}
	}
}
func roomInstruction(line string) (string, string) {
	if kind, value := roomMediaEvent(line); kind != "" {
		return kind, value
	}
	if i := strings.Index(line, "DIALOG_CUE_RESULT "); i >= 0 && strings.Contains(line, "/XiaoSeekX08E(") {
		return "room-cue", strings.TrimSpace(line[i+len("DIALOG_CUE_RESULT "):])
	}
	if strings.Contains(line, "/XiaoSeekX08E(") {
		if _, id, ok := strings.Cut(line, "DIALOG_QUIET_RETURNED "); ok {
			return "room-quiet-returned", strings.TrimSpace(id)
		}
		if _, id, ok := strings.Cut(line, "DIALOG_QUIET_FAILED "); ok {
			return "room-quiet-failed", strings.TrimSpace(id)
		}
	}
	if strings.Contains(line, "/MICO.speech(") && strings.HasSuffix(line, "nlp request 退出当前对话") {
		return "room-quiet-dispatched", ""
	}
	if strings.Contains(line, "/MICO.player(") && (strings.HasSuffix(line, "[TtsPcmPlayer]: stopPlayer: pause audio player success!") || strings.HasSuffix(line, "[TtsPcmPlayer]: stopPlayer: Stop audio player success!")) {
		return "room-player-stopped", ""
	}
	// This player callback carries the same dialog_id as Speak and can precede it.
	if strings.Contains(line, "/MICO.speech(") {
		if _, id, ok := strings.Cut(line, "] onPlayStart="); ok && id != "" {
			return "room-player", strings.TrimSpace(id)
		}
		if strings.Contains(line, "[AsrTtsCard] onWakeup, isVoiceWakeup=true,") {
			return "room-wake", "voice"
		}
		if strings.HasSuffix(line, "[AsrTtsCard] onWakeupWithoutSound") {
			return "room-wake", ""
		}
	}
	i := strings.Index(line, "instruction=")
	if i < 0 {
		return "", ""
	}
	var v struct {
		Header struct {
			Namespace, Name string
			ID              string `json:"dialog_id"`
		}
		Payload struct {
			Text    string
			Final   bool `json:"is_final"`
			Results []struct{ Text string }
		}
	}
	if json.Unmarshal([]byte(line[i+len("instruction="):]), &v) != nil || v.Header.ID == "" {
		return "", ""
	}
	id := v.Header.ID
	switch v.Header.Namespace + "." + v.Header.Name {
	case "SpeechRecognizer.RecognizeResult":
		if !v.Payload.Final {
			return "room-partial", id
		}
		if len(v.Payload.Results) > 0 {
			return "room-final", id + "\n" + v.Payload.Results[0].Text
		}
	case "SpeechSynthesizer.Speak":
		return "room-speak", id + "\n" + v.Payload.Text
	case "Dialog.Finish":
		return "room-finish", id
	}
	return "", ""
}

// An ASR sequence that began before the microphone handoff can never become
// the user's answer, even if its final result arrives after the handoff.
func (d *modelDialog) allowCapture(id string) bool {
	if id == "" {
		return false
	}
	if d.captureID != id {
		d.captureID = id
		d.captureEligible = d.phase == "listen"
	}
	return d.captureEligible && d.phase == "listen"
}
func (d *modelDialog) playerStart(id string) {
	d.playerID = id
	if id != "" && id == d.nativeGate.id {
		d.nativeGate.hasPlayer = true
		d.nativeGate.ended = false
	}
}

// The native acknowledgement can last much longer than the first-input window.
// Interrupt only the playback positively identified as this bare summon's reply.
func (d *modelDialog) takeQuietRequest() string {
	g := &d.nativeGate
	if d.cfg.Model != "X08E" || d.phase != "initial" || !d.roomPlaying || g.id == "" ||
		g.id != d.cardID || g.id != d.playerID || !g.hasSpeech || !g.started || g.ended || g.cutRequested {
		return ""
	}
	g.cutRequested = true
	return g.id
}
func (d *modelDialog) quietEvent(kind, id string) {
	g := &d.nativeGate
	if !g.cutRequested || g.id == "" {
		return
	}
	switch kind {
	case "room-quiet-failed":
		if g.id == id {
			g.cutFailed = true
			log.Print("dialog native interruption unavailable")
		}
	case "room-quiet-returned":
		if id == g.id {
			g.cutDispatched = true
		}
	case "room-quiet-dispatched":
		g.cutDispatched = true
	case "room-player-stopped":
		if g.id == d.cardID && g.id == d.playerID && g.started {
			g.playback("tts-end")
			d.roomPlaying = false
		}
	}
}
func (d *modelDialog) roomGateTick(now time.Time) {
	if d.nativeGate.id == "" {
		return
	}
	if id := d.takeQuietRequest(); id != "" {
		fmt.Println("DIALOG_QUIET_NATIVE " + id)
		log.Print("dialog native interruption requested")
	}
	if d.nativeGate.quiet() && !d.roomPlaying {
		log.Print("dialog native reply drained")
		d.nativeGate = nativeReplyGate{}
	} else if !now.Before(d.nativeGate.deadline) {
		log.Print("dialog native reply unconfirmed; no microphone")
		d.abandonMutedTurn()
	}
}

// Native wake requests from XiaoSeek are issued only after this gate drains.
func (d *modelDialog) abandonMutedTurn() {
	d.reset()
	d.roomPlaying = false
	d.playerID, d.cardID, d.speakID = "", "", ""
}

func (d *modelDialog) interruptMute() bool {
	if d.nativeGate.id == "" {
		return false
	}
	d.abandonMutedTurn()
	log.Print("dialog native wake interrupted mute")
	return true
}

func (d *modelDialog) interruptAnswer(now time.Time, physical bool) {
	rated := d.phase == "render" && d.audioPath != ""
	if d.fallback || (!rated && (d.phase != "speech" || !physical)) {
		return
	}
	thread := d.conversation
	d.reset()
	d.conversation = thread
	d.phase, d.until = "listen", now.Add(13*time.Second)
	if rated {
		log.Print("dialog rated answer interrupted by physical wake")
	} else {
		log.Print("dialog native answer interrupted by physical wake")
	}
}

func (d *modelDialog) roomPrompt(now time.Time) {
	d.speakID = ""
	d.expected = roomWelcome
	d.matched = false
	d.started = false
	if err := d.native("say", d.expected); err != nil {
		log.Print("dialog welcome failed")
		d.reset()
		return
	}
	d.phase = "welcome"
	d.until = now.Add(25 * time.Second)
	log.Print("dialog welcome submitted")
}
func (d *modelDialog) beginCue(now time.Time) {
	d.cueTicket = fmt.Sprintf("%x", now.UnixNano())
	d.phase = "cue"
	d.until = now.Add(4 * time.Second)
	fmt.Println("DIALOG_CUE " + d.cueTicket)
}
func (d *modelDialog) cueResult(result string, now time.Time) {
	if d.phase != "cue" || d.cueTicket == "" {
		return
	}
	id, status, ok := strings.Cut(result, " ")
	if !ok || id != d.cueTicket {
		return
	}
	d.cueTicket = ""
	if status != "ok" {
		log.Print("dialog chime failed; no microphone")
		d.reset()
		return
	}
	log.Print("dialog chime completed")
	d.phase = "open"
	d.next = now
}
