package main

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"os/exec"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gorilla/websocket"
)

type packet struct {
	stamp int64
	data  []byte
}
type audioStream struct {
	packets chan packet
	cancel  context.CancelFunc
	done    chan struct{}
	size    atomic.Int32
}
type object = map[string]any

const bufferCapacity = 524288

func playSendspin(ctx context.Context, c speakerConfig, emit func(message)) {
	for ctx.Err() == nil {
		err := sendspinSession(ctx, c, emit)
		if ctx.Err() != nil {
			return
		}
		if err != nil {
			log.Print("music server disconnected; reconnecting")
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(3 * time.Second):
		}
	}
}

func sendspinSession(parent context.Context, c speakerConfig, emit func(message)) error {
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	dial := websocket.Dialer{HandshakeTimeout: 6 * time.Second}
	conn, resp, err := dial.DialContext(ctx, c.Sendspin, http.Header{})
	if err != nil {
		if resp != nil {
			resp.Body.Close()
		}
		return err
	}
	defer conn.Close()
	stopClose := context.AfterFunc(ctx, func() { conn.Close() })
	defer stopClose()
	conn.SetReadLimit(1 << 20)
	var mu sync.Mutex
	send := func(kind string, payload object) error {
		mu.Lock()
		defer mu.Unlock()
		conn.SetWriteDeadline(time.Now().Add(3 * time.Second))
		return conn.WriteJSON(object{"type": kind, "payload": payload})
	}
	start := time.Now()
	now := func() int64 { return time.Since(start).Microseconds() }
	format := object{"codec": "pcm", "channels": 2, "sample_rate": 44100, "bit_depth": 16}
	err = send("client/hello", object{"client_id": c.PlayerID, "name": "XiaoSeek S12A", "version": 1, "supported_roles": []string{"player@v1"}, "device_info": object{"product_name": "Xiaomi S12A", "manufacturer": "Xiaomi", "software_version": "0.1.0"}, "player@v1_support": object{"supported_formats": []object{format}, "buffer_capacity": bufferCapacity, "supported_commands": []string{"volume", "mute"}}})
	if err != nil {
		return err
	}
	go func() {
		t := time.NewTicker(3 * time.Second)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				if send("client/time", object{"client_transmitted": now()}) != nil {
					cancel()
					return
				}
			}
		}
	}()
	var offset atomic.Int64
	var synced atomic.Bool
	var gain atomic.Int32
	gain.Store(100)
	var muted atomic.Bool
	state := func() error {
		return send("client/state", object{"player": object{"state": "synchronized", "volume": gain.Load(), "muted": muted.Load()}})
	}
	var stream *audioStream
	stop := func() {
		if stream != nil {
			stream.cancel()
			<-stream.done
			stream = nil
		}
	}
	defer stop()
	open := func() {
		stop()
		outCtx, kill := context.WithCancel(ctx)
		s := &audioStream{packets: make(chan packet, 256), cancel: kill, done: make(chan struct{})}
		stream = s
		go func() {
			defer close(s.done)
			err := writePCM(outCtx, "/usr/bin/aplay", s, &offset, &synced, &gain, &muted, now, emit)
			if err != nil && outCtx.Err() == nil {
				log.Print("ALSA playback unavailable; retrying music connection")
				cancel()
			}
		}()
	}
	accepting := false
	for {
		conn.SetReadDeadline(time.Now().Add(20 * time.Second))
		kind, data, err := conn.ReadMessage()
		if err != nil {
			return err
		}
		if kind == websocket.BinaryMessage {
			if !accepting || stream == nil || len(data) <= 9 || data[0] != 4 {
				continue
			}
			pcm := data[9:]
			if len(pcm)%4 != 0 || len(pcm) > bufferCapacity {
				return errors.New("invalid PCM block")
			}
			if stream.size.Add(int32(len(pcm))) > bufferCapacity {
				return errors.New("music buffer full")
			}
			select {
			case stream.packets <- packet{int64(binary.BigEndian.Uint64(data[1:9])), pcm}:
			case <-stream.done:
				return errors.New("ALSA output closed")
			case <-ctx.Done():
				return ctx.Err()
			}
			continue
		}
		if kind != websocket.TextMessage {
			continue
		}
		var msg struct {
			Type    string
			Payload struct {
				ClientTransmitted int64 `json:"client_transmitted"`
				ServerReceived    int64 `json:"server_received"`
				ServerTransmitted int64 `json:"server_transmitted"`
				Player            *struct {
					Codec    string
					Rate     int `json:"sample_rate"`
					Depth    int `json:"bit_depth"`
					Channels int
					Volume   *int
					Mute     *bool
				}
			}
		}
		if json.Unmarshal(data, &msg) != nil {
			return errors.New("invalid Sendspin message")
		}
		p := msg.Payload
		switch msg.Type {
		case "server/hello":
			if err = send("client/time", object{"client_transmitted": now()}); err != nil {
				return err
			}
		case "server/time":
			offset.Store(((p.ServerReceived - p.ClientTransmitted) + (p.ServerTransmitted - now())) / 2)
			if !synced.Swap(true) {
				if err = state(); err != nil {
					return err
				}
			}
		case "stream/start":
			if p.Player != nil {
				if p.Player.Codec != "pcm" || p.Player.Rate != 44100 || p.Player.Depth != 16 || p.Player.Channels != 2 {
					return errors.New("unsupported stream format")
				}
				open()
				accepting = true
			}
		case "stream/clear":
			if accepting {
				open()
			}
		case "stream/end":
			if accepting {
				close(stream.packets)
				accepting = false
			}
		case "server/command":
			if p.Player != nil {
				if p.Player.Volume != nil {
					gain.Store(int32(max(0, min(100, *p.Player.Volume))))
				}
				if p.Player.Mute != nil {
					muted.Store(*p.Player.Mute)
				}
				if err = state(); err != nil {
					return err
				}
			}
		}
	}
}

func writePCM(ctx context.Context, executable string, s *audioStream, offset *atomic.Int64, synced *atomic.Bool, gain *atomic.Int32, muted *atomic.Bool, now func() int64, emit func(message)) (outputErr error) {
	var cmd *exec.Cmd
	var pipe io.WriteCloser
	defer func() {
		if cmd != nil {
			pipe.Close()
			if err := cmd.Wait(); err != nil && outputErr == nil {
				outputErr = err
			}
		}
	}()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case chunk, ok := <-s.packets:
			if !ok {
				return nil
			}
			s.size.Add(-int32(len(chunk.data)))
			first := cmd == nil
			if first {
				delay := (chunk.stamp - offset.Load() - now())
				if synced.Load() && delay > 0 && delay < 5_000_000 {
					select {
					case <-ctx.Done():
						return ctx.Err()
					case <-time.After(time.Duration(delay) * time.Microsecond):
					}
				}
				child := exec.CommandContext(ctx, executable, "-q", "-D", "default", "-t", "raw", "-f", "S16_LE", "-c", "2", "-r", "44100")
				var err error
				pipe, err = child.StdinPipe()
				if err != nil {
					return err
				}
				if err = child.Start(); err != nil {
					pipe.Close()
					return err
				}
				cmd = child
			}
			vol := gain.Load()
			if muted.Load() {
				vol = 0
			}
			if vol != 100 {
				for i := 0; i < len(chunk.data); i += 2 {
					v := int32(int16(binary.LittleEndian.Uint16(chunk.data[i:])))
					binary.LittleEndian.PutUint16(chunk.data[i:], uint16(int16(v*vol/100)))
				}
			}
			if _, err := pipe.Write(chunk.data); err != nil {
				return err
			}
			if first {
				emit(message{Kind: "playback", Text: "pcm"})
			}
		}
	}
}
