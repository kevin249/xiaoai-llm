package main

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"io"
	"log"
	"os/exec"
	"strconv"

	"github.com/hajimehoshi/go-mp3"
)

func playNativeAtRate(ctx context.Context, text, config string, rate int) error {
	f, err := synthesizeSpeech(ctx, text)
	if err != nil {
		return err
	}
	defer f.Close()
	decoder, err := mp3.NewDecoder(f)
	if err != nil {
		// A firmware that returned WAV can still play the same file.
		if _, seekErr := f.Seek(0, io.SeekStart); seekErr != nil {
			return err
		}
		log.Print("dialog rate unavailable for native audio format")
		return playSpeech(ctx, f, config)
	}
	const limit = 32 << 20
	pcm, err := io.ReadAll(io.LimitReader(decoder, limit+1))
	if err != nil || len(pcm) == 0 || len(pcm) > limit {
		return errors.New("invalid native speech PCM")
	}
	audio, err := speechTempo(ctx, pcm, decoder.SampleRate(), rate)
	if err != nil {
		return err
	}
	cmd := exec.CommandContext(ctx, "/usr/bin/aplay", "-q", "-D", "xiaoseek_model",
		"-t", "raw", "-f", "S16_LE", "-c", "2", "-r", strconv.Itoa(decoder.SampleRate()))
	cmd.Env = modelPlayerEnv(config)
	cmd.Stdin = bytes.NewReader(audio)
	log.Printf("dialog rated playback speed=%.1fx", float64(rate)/10)
	return cmd.Run()
}

// Overlap nearby matching waveform segments instead of resampling the voice.
// Each sample frame is stereo 16-bit PCM from the firmware MP3 decoder.
func speechTempo(ctx context.Context, pcm []byte, hz, rate int) ([]byte, error) {
	const frameBytes = 4
	frames := len(pcm) / frameBytes
	if frames == 0 || rate < 5 || rate > 15 || hz < 8000 {
		return nil, errors.New("invalid speech tempo input")
	}
	hop, radius := hz/50, hz/200
	outFrames := frames * 10 / rate
	out := make([]byte, outFrames*frameBytes)
	copy(out, pcm[:min(hop, frames)*frameBytes])
	sample := func(b []byte, frame, channel int) int {
		return int(int16(binary.LittleEndian.Uint16(b[frame*frameBytes+channel*2:])))
	}
	lastSource := 0
	for dest := hop; dest < outFrames; dest += hop {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		source := min(dest*rate/10, max(0, frames-hop*2))
		best, bestScore := source, int64(-1)
		overlap := min(hop, outFrames-dest)
		for at := max(0, source-radius); at <= min(source+radius, frames-overlap); at += 4 {
			var score int64
			for i := 0; i < overlap && lastSource+hop+i < frames; i += 16 {
				difference := sample(pcm, at+i, 0) - sample(pcm, lastSource+hop+i, 0)
				score += int64(difference) * int64(difference)
			}
			if bestScore < 0 || score < bestScore {
				best, bestScore = at, score
			}
		}
		for i := 0; i < overlap; i++ {
			for channel := 0; channel < 2; channel++ {
				end := sample(pcm, min(best+i, frames-1), channel)
				begin := sample(pcm, min(lastSource+hop+i, frames-1), channel)
				mixed := (begin*(hop-i) + end*i) / hop
				binary.LittleEndian.PutUint16(out[(dest+i)*frameBytes+channel*2:], uint16(int16(mixed)))
			}
		}
		lastSource = best
	}
	return out, nil
}
