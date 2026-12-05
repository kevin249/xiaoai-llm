package main

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// The S12A firmware routes default PCM through mysoftvol and notification
// sounds through notifyvol. Both ultimately feed dmixer. Keep Master at the
// user's setting and give only the model's aplay process a separate PCM.
type dialogAudio struct {
	voice, notify          volumeGuard
	readGain               func() ([2]float64, error)
	lockMuted              func() (*os.File, error)
	mixerLock              *os.File
	mediaVolumeFile        string
	config                 string
	recoveryPending        bool
	drainSince, lastSpeech time.Time
	nativeSpeaking         bool
}

func newDialogAudio(dir string) *dialogAudio {
	return &dialogAudio{
		voice:           &s12aVolume{path: filepath.Join(dir, "mysoftvol.restore"), control: "mysoftvol"},
		notify:          &s12aVolume{path: filepath.Join(dir, "notifyvol.restore"), control: "notifyvol"},
		readGain:        nativePlaybackGain,
		lockMuted:       lockMutedMixer,
		mediaVolumeFile: filepath.Join(dir, "media-percent.restore"),
	}
}

// Measure the firmware softvol transfer at the user's current setting. The
// file/null sink receives the reference samples without opening the speaker.
func nativePlaybackGain() (gain [2]float64, err error) {
	dir, err := os.MkdirTemp("", "xiaoseek-level-")
	if err != nil {
		return gain, err
	}
	defer os.RemoveAll(dir)
	conf := filepath.Join(dir, "alsa.conf")
	output := filepath.Join(dir, "samples")
	config := fmt.Sprintf(`</usr/share/alsa/alsa.conf>
pcm.xiaoseek_level { type softvol slave.pcm { type file slave.pcm "null" file %q format "raw" } control { name "mysoftvol" card 0 } min_dB -100.0 max_dB 0.0 }
`, output)
	if err = os.WriteFile(conf, []byte(config), 0600); err != nil {
		return gain, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "/usr/bin/aplay", "-q", "-D", "xiaoseek_level", "-t", "raw", "-c2", "-f", "S32_LE", "-r48000")
	cmd.Env = modelPlayerEnv(conf)
	cmd.Stdin = bytes.NewReader(bytes.Repeat([]byte{0, 0, 0, 64}, 200))
	if err = cmd.Run(); err != nil {
		return gain, fmt.Errorf("measure firmware gain: %w", err)
	}
	f, err := os.Open(output)
	if err != nil {
		return gain, err
	}
	defer f.Close()
	var frame [8]byte
	if _, err = io.ReadFull(f, frame[:]); err != nil {
		return gain, err
	}
	for i := range gain {
		sample := binary.LittleEndian.Uint32(frame[i*4:])
		if sample > 1<<30 {
			return gain, errors.New("invalid reference sample")
		}
		gain[i] = float64(sample) / (1 << 30)
	}
	return gain, nil
}

func modelPCM(gain [2]float64) string {
	return fmt.Sprintf(`</usr/share/alsa/alsa.conf>
pcm.xiaoseek_model {
 type plug
 slave {
  channels 2
  format S32_LE
  rate 48000
  pcm {
   type route
   slave.pcm "eq"
   slave.channels 2
   ttable.0.0 %.12f
   ttable.1.1 %.12f
  }
 }
}
`, gain[0], gain[1])
}

func (a *dialogAudio) acquire() error {
	if a.config != "" && !a.recoveryPending {
		a.drainSince = time.Time{}
		return nil
	}
	// A previous failed restoration must be retried before sampling the gain.
	if err := a.restore(); err != nil {
		return err
	}
	levels, err := a.readGain()
	if err != nil {
		return err
	}
	conf := modelPCM(levels)
	f, err := os.CreateTemp("", "xiaoseek-pcm-*.conf")
	if err != nil {
		return err
	}
	_, writeErr := f.WriteString(conf)
	closeErr := f.Close()
	err = errors.Join(writeErr, closeErr)
	if err == nil && a.mediaVolumeFile != "" {
		err = saveMediaPercent(a.mediaVolumeFile)
	}
	if err == nil {
		err = a.voice.Mute()
	}
	if err == nil {
		err = a.notify.Mute()
	}
	if err == nil && a.lockMuted != nil {
		a.mixerLock, err = a.lockMuted()
	}
	if err != nil {
		os.Remove(f.Name())
		return errors.Join(err, a.restore())
	}
	a.config = f.Name()
	log.Print("dialog native audio isolated")
	return nil
}

func (a *dialogAudio) restore() error {
	if a.mixerLock != nil {
		a.mixerLock.Close()
		a.mixerLock = nil
	}
	err := errors.Join(a.voice.Restore(), a.notify.Restore())
	if err == nil && a.mediaVolumeFile != "" {
		err = restoreMediaPercent(a.mediaVolumeFile)
	}
	a.recoveryPending = err != nil
	if a.config != "" {
		os.Remove(a.config)
		a.config = ""
	}
	a.drainSince = time.Time{}
	return err
}

func (a *dialogAudio) observe(kind, text string, now time.Time) {
	if kind == "speak" || kind == "playback" && text == "tts-start" {
		a.nativeSpeaking = true
		a.lastSpeech = now
	} else if kind == "playback" && (text == "tts-end" || text == "tts-idle") {
		a.nativeSpeaking = false
		a.lastSpeech = now
	}
}

func (a *dialogAudio) drain(now time.Time) {
	if a.recoveryPending && (a.drainSince.IsZero() || now.Sub(a.drainSince) >= time.Second) {
		_ = a.restore()
		a.drainSince = now
	}
	if a.config == "" {
		return
	}
	if a.drainSince.IsZero() {
		a.drainSince = now
	}
	// Let a queued native response finish silently after the last model chunk.
	// Bound recovery if the firmware loses its player-end event.
	if now.Sub(a.drainSince) < 90*time.Second && (a.nativeSpeaking || now.Sub(a.drainSince) < 2*time.Second || now.Sub(a.lastSpeech) < 500*time.Millisecond) {
		return
	}
	if err := a.restore(); err != nil {
		log.Print("dialog audio recovery pending: ", err)
	}
}

func modelPlayerEnv(config string) []string {
	var env []string
	for _, v := range os.Environ() {
		if !strings.HasPrefix(v, "ALSA_CONFIG_PATH=") {
			env = append(env, v)
		}
	}
	return append(env, "ALSA_CONFIG_PATH="+config)
}
