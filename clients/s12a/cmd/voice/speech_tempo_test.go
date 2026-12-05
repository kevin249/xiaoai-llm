package main

import (
	"context"
	"encoding/binary"
	"math"
	"testing"
)

func TestSpeechTempoPreservesPitch(t *testing.T) {
	const hz = 24000
	input := make([]byte, hz*4)
	for n := 0; n < hz; n++ {
		value := uint16(int16(14000 * math.Sin(2*math.Pi*440*float64(n)/hz)))
		binary.LittleEndian.PutUint16(input[n*4:], value)
		binary.LittleEndian.PutUint16(input[n*4+2:], value)
	}
	for rate := 5; rate <= 15; rate++ {
		out, err := speechTempo(context.Background(), input, hz, rate)
		if err != nil || len(out) != hz*10/rate*4 {
			t.Fatalf("rate %d: %d bytes, %v", rate, len(out), err)
		}
		var rising int
		for n := 1; n < len(out)/4; n++ {
			if int16(binary.LittleEndian.Uint16(out[(n-1)*4:])) < 0 &&
				int16(binary.LittleEndian.Uint16(out[n*4:])) >= 0 {
				rising++
			}
		}
		frequency := float64(rising*hz*4) / float64(len(out))
		if math.Abs(frequency-440) > 12 {
			t.Errorf("rate %d changed pitch to %.1f Hz", rate, frequency)
		}
	}
}
