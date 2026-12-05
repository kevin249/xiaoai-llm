package main

import (
	"log"
	"time"
)

// Instruction and event logs are tailed independently. Retain observations
// even when the player's callback reaches us before the final ASR result.
type firmwareTurn struct {
	id                               string
	speech, started, ended, finished bool
	mediaPlaying                     bool
	groupStarted, groupEnded         bool
	asrSeen, finalSeen               bool
	wakeSeen                         bool
	startedDuringOutput              bool
	listenEpoch                      uint64
}

func (d *modelDialog) firmwareTurn(id string) *firmwareTurn {
	if id == "" {
		return nil
	}
	for i := range d.history {
		if d.history[i].id == id {
			return &d.history[i]
		}
	}
	row := &d.history[d.historyNext]
	d.historyNext = (d.historyNext + 1) % len(d.history)
	*row = firmwareTurn{id: id}
	return row
}

func (d *modelDialog) trackFirmware(e message) {
	r := d.firmwareTurn(e.DialogID)
	if r == nil {
		return
	}
	switch e.Kind {
	case "player-group":
		if e.Text == "start" {
			r.groupStarted, r.groupEnded = true, false
		} else if e.Text == "stop" {
			r.groupEnded = true
		}
	case "partial", "query":
		if !r.asrSeen {
			r.asrSeen = true
			r.startedDuringOutput = d.phase != "" && d.phase != "listen"
			if d.phase == "listen" {
				r.listenEpoch = d.listenEpoch
			}
		}
	case "speak":
		r.speech = true
	case "finish":
		r.finished = true
	case "playback":
		switch e.Text {
		case "tts-start":
			r.started = true
			r.ended = false
		case "tts-end":
			if r.started {
				r.ended = true
			}
		case "preview-start":
			r.mediaPlaying = true
		case "preview-end":
			r.mediaPlaying = false
		}
	case "wake":
		if r.wakeSeen || r.finalSeen {
			return
		}
		r.wakeSeen = true
		if d.phase != "" && e.DialogID != d.nativeTurn {
			// PNS already opened the mic for the physical wake. Cancel the
			// old aplay/query, keep the agent, and adopt this recognition.
			conversation, rounds := d.conversation, d.rounds
			d.reset()
			d.conversation, d.rounds = conversation, rounds
			d.phase, d.nativeTurn = "listen", e.DialogID
			d.listenEpoch++
			d.until = time.Now().Add(13 * time.Second)
			r.startedDuringOutput, r.listenEpoch = false, d.listenEpoch
			log.Printf("dialog interrupted by physical wake id=%s", e.DialogID)
		}
	}
}

func (d *modelDialog) acceptQuery(e message) bool {
	r := d.firmwareTurn(e.DialogID)
	if r == nil {
		route, _ := parseSummon(e.Text)
		return d.phase == "" && route == ""
	}
	if r.finalSeen {
		return false
	}
	r.finalSeen = true
	if roomMusicStop(e.Text) != "" {
		return true
	}
	if r.startedDuringOutput {
		return false
	}
	if d.phase == "" {
		return true
	}
	return d.phase == "listen" && r.listenEpoch == d.listenEpoch
}

func (d *modelDialog) nativeFinished() bool {
	if d.nativeTurn == "" {
		return true
	}
	r := d.firmwareTurn(d.nativeTurn)
	if r.groupStarted || r.groupEnded {
		return r.finished && r.groupEnded && !r.mediaPlaying
	}
	return r.finished && !r.mediaPlaying && ((!r.speech && !r.started) || r.ended)
}
