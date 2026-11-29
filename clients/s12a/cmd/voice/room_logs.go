package main

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

type roomLogAccess struct {
	Speaker string
	PC      string
	MAC     string
}

// Match a complete ARP entry on the local wireless interface. Fail closed when
// the peer is routed, the neighbour record is missing, or firmware denies access.
func (a roomLogAccess) allows(peer, arp string) bool {
	if peer != a.PC {
		return false
	}
	for _, row := range strings.Split(arp, "\n") {
		f := strings.Fields(row)
		if len(f) == 6 && f[0] == peer && f[2] == "0x2" && strings.EqualFold(f[3], a.MAC) && f[5] == "wlan0" {
			return true
		}
	}
	return false
}

type roomLogLine struct {
	ID   uint64 `json:"id"`
	At   string `json:"at"`
	Text string `json:"text"`
}

type roomLogs struct {
	mu      sync.Mutex
	lines   []roomLogLine
	next    uint64
	started string
}

func (r *roomLogs) record(line string) {
	if r == nil {
		return
	}
	// Split the log header first. An embedded tag in a cloud payload is not a log source.
	tag, message, ok := strings.Cut(line, "): ")
	if !ok {
		return
	}
	switch {
	case strings.HasPrefix(tag, "I/MICO.speech("):
		_, words, ok := strings.Cut(message, "[SpeechManager]:MSG_ASR_FINAL_RESULT:")
		if !ok || strings.TrimSpace(words) == "" {
			return
		}
		message = "语音识别 " + words
	case strings.HasPrefix(tag, "I/XiaoSeekX08E("), strings.HasPrefix(tag, "W/XiaoSeekX08E("), strings.HasPrefix(tag, "E/XiaoSeekX08E("):
	default:
		return
	}
	r.appendMessage(message)
}

func (r *roomLogs) appendMessage(message string) {
	chars := []rune(message)
	if len(chars) > 600 {
		message = string(chars[:600]) + "…"
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.next++
	if len(r.lines) == 200 {
		copy(r.lines, r.lines[1:])
		r.lines = r.lines[:199]
	}
	r.lines = append(r.lines, roomLogLine{r.next, time.Now().UTC().Format(time.RFC3339Nano), message})
}

func startRoomLogs(ctx context.Context, dir string) *roomLogs {
	b, err := os.ReadFile(filepath.Join(dir, "room-log-access.json"))
	if os.IsNotExist(err) {
		return nil
	}
	var access roomLogAccess
	if err != nil || json.Unmarshal(b, &access) != nil || !privateIPv4(access.Speaker) || !privateIPv4(access.PC) {
		log.Print("invalid room log access configuration")
		return nil
	}
	mac, err := net.ParseMAC(access.MAC)
	if err != nil || len(mac) != 6 {
		log.Print("invalid room log peer address")
		return nil
	}
	pair, err := tls.LoadX509KeyPair(filepath.Join(dir, "room-log.crt"), filepath.Join(dir, "room-log.key"))
	if err != nil {
		log.Print("room log server certificate unavailable")
		return nil
	}
	r := &roomLogs{started: time.Now().UTC().Format(time.RFC3339Nano)}
	srv := &http.Server{
		TLSConfig:         &tls.Config{Certificates: []tls.Certificate{pair}, MinVersion: tls.VersionTLS12},
		ReadHeaderTimeout: 3 * time.Second, WriteTimeout: 5 * time.Second, IdleTimeout: 5 * time.Second,
		MaxHeaderBytes: 4096, ErrorLog: log.New(io.Discard, "", 0),
		Handler: http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			peer, _, _ := net.SplitHostPort(req.RemoteAddr)
			arp, err := os.ReadFile("/proc/net/arp")
			if err != nil || !access.allows(peer, string(arp)) {
				http.Error(w, "forbidden", http.StatusForbidden)
				return
			}
			if req.URL.Path != "/logs" || req.URL.RawQuery != "" {
				http.NotFound(w, req)
				return
			}
			if req.Method != http.MethodGet {
				w.Header().Set("Allow", "GET")
				http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
				return
			}
			r.mu.Lock()
			rows := append([]roomLogLine{}, r.lines...)
			r.mu.Unlock()
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
			w.Header().Set("Cache-Control", "no-store")
			_ = json.NewEncoder(w).Encode(struct {
				Session string        `json:"session"`
				Lines   []roomLogLine `json:"lines"`
			}{r.started, rows})
		}),
	}
	context.AfterFunc(ctx, func() { _ = srv.Close() })
	go func() {
		for ctx.Err() == nil {
			// Wi-Fi can acquire its address after BOOT_COMPLETED.
			ln, err := net.Listen("tcp4", net.JoinHostPort(access.Speaker, "55443"))
			if err == nil {
				_ = srv.ServeTLS(ln, "", "")
			}
			select {
			case <-ctx.Done():
				return
			case <-time.After(3 * time.Second):
			}
		}
	}()
	return r
}

func privateIPv4(s string) bool {
	ip := net.ParseIP(s)
	return ip.To4() != nil && ip.IsPrivate()
}
