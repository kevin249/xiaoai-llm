package main

import (
	"bufio"
	"context"
	"fmt"
	"html/template"
	"io"
	"log"
	"net"
	"net/http"
	"net/netip"
	"os"
	"os/exec"
	"os/signal"
	"regexp"
	"strings"
	"sync"
	"syscall"
	"time"
)

// Set from the selected APK target at build time.
var model = "LX04"
var voicePackage = "cn.xiaoseek." + strings.ToLower(model)
var voiceTag = "XiaoSeek" + model
var recoveryTag = model + "Recovery"

var page = template.Must(template.New("room").Parse(`<!doctype html><html lang="zh-CN"><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>XiaoSeek {{.Model}} 恢复</title><h1>XiaoSeek {{.Model}} 恢复</h1><form method="post" action="/start"><button>启动 XiaoSeek</button></form><h2>系统日志</h2><p><a href="/">刷新</a> · <a href="/logs">查看纯文本</a></p><pre>{{.Logs}}</pre></html>`))

var systemLine = regexp.MustCompile(`^(\d\d-\d\d \d\d:\d\d:\d\d\.\d+)\s+[VDIWEF]/(ActivityManager|DuraSpeed|` + regexp.QuoteMeta(voiceTag) + `|` + regexp.QuoteMeta(recoveryTag) + `)\s*\(\s*\d+\): (.*)$`)
var targetPackage = regexp.MustCompile(`\b` + regexp.QuoteMeta(voicePackage) + `(?:\.recovery)?(?:[^a-zA-Z0-9_.]|$)`)

func selectRecord(line string) string {
	m := systemLine.FindStringSubmatch(line)
	if m == nil {
		return ""
	}
	tag, msg := m[2], m[3]
	switch tag {
	case "ActivityManager":
		if !targetPackage.MatchString(msg) {
			return ""
		}
		pkg := voicePackage
		if strings.Contains(msg, voicePackage+".recovery") {
			pkg += ".recovery"
		}
		switch {
		case strings.HasPrefix(msg, "Force stopping "):
			msg = "Force stopping " + pkg
		case strings.HasPrefix(msg, "Start proc "):
			msg = "Start proc " + pkg
		case strings.HasPrefix(msg, "Killing "):
			msg = "Killing " + pkg
		case strings.HasPrefix(msg, "Process ") && strings.Contains(msg, "has died"):
			msg = "Process " + pkg + " has died"
		default:
			return ""
		}
	case "DuraSpeed":
		if !strings.Contains(msg, "suppressPackages") || !targetPackage.MatchString(msg) {
			return ""
		}
		if strings.Contains(msg, voicePackage+".recovery") {
			msg = "suppressPackages: recovery"
		} else {
			msg = "suppressPackages: voice"
		}
	case voiceTag, recoveryTag:
		// Only publish known lifecycle messages, never arbitrary application log text.
		switch msg {
		case "requested XiaoSeek start over Wi-Fi", "system could not schedule service recovery",
			"native music session connected", "music server connected", "music PCM playing",
			"music link retry", "recovery configuration unavailable or invalid",
			"starting voice service after android.intent.action.BOOT_COMPLETED",
			"starting voice service after android.intent.action.MY_PACKAGE_REPLACED",
			"requested saved background permissions from DuraSpeed":
		default:
			switch {
			case strings.HasPrefix(msg, "XiaoSeek start failed: "):
				msg = "XiaoSeek start failed"
			case strings.HasPrefix(msg, "startup failed: "):
				msg = "voice service startup failed"
			case strings.HasPrefix(msg, "client failed: "):
				msg = "voice client failed"
			default:
				return ""
			}
		}
	}
	return fmt.Sprintf("%s [%s] %s", m[1], tag, msg)
}

type history struct {
	mu      sync.Mutex
	entries []string
}

func (h *history) add(line string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if len(h.entries) == 200 {
		copy(h.entries, h.entries[1:])
		h.entries = h.entries[:199]
	}
	h.entries = append(h.entries, line)
}

func (h *history) snapshot() string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return strings.Join(h.entries, "\n") + "\n"
}

func (h *history) collect(ctx context.Context) {
	for ctx.Err() == nil {
		cmd := exec.CommandContext(ctx, "/system/bin/logcat", "-b", "system", "-b", "main", "-T", "800", "-v", "time", "-s",
			"ActivityManager:I", "DuraSpeed:D", voiceTag+":I", recoveryTag+":I")
		out, err := cmd.StdoutPipe()
		if err == nil {
			err = cmd.Start()
		}
		if err == nil {
			scan := bufio.NewScanner(out)
			scan.Buffer(make([]byte, 65536), 1<<20)
			for scan.Scan() {
				if line := selectRecord(scan.Text()); line != "" {
					h.add(line)
				}
			}
			_ = out.Close()
			_ = cmd.Wait()
		}
		if ctx.Err() == nil {
			h.add("系统日志连接中断，正在重新连接")
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(3 * time.Second):
		}
	}
}

type recovery struct {
	config networkConfig
	logs   *history
	start  func() bool
}

func (s recovery) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	peer, err := netip.ParseAddrPort(r.RemoteAddr)
	if err != nil || !s.config.allows(peer.Addr()) || r.Host != s.config.listen.String() {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; form-action 'self'; frame-ancestors 'none'; base-uri 'none'")
	if r.URL.RawQuery != "" || r.URL.ForceQuery {
		http.Error(w, "no parameters accepted", 400)
		return
	}
	switch r.URL.EscapedPath() {
	case "/", "/logs":
		if r.Method != "GET" {
			w.Header().Set("Allow", "GET")
			http.Error(w, "GET required", 405)
			return
		}
		data := s.logs.snapshot()
		if r.URL.Path == "/logs" {
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
			_, _ = io.WriteString(w, data)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_ = page.Execute(w, struct{ Model, Logs string }{model, data})
	case "/start":
		if r.Method != "POST" {
			w.Header().Set("Allow", "POST")
			http.Error(w, "POST required", 405)
			return
		}
		origin := "http://" + s.config.listen.String()
		src := r.Header.Get("Origin")
		if (src != origin && !(src == "" && r.Header.Get("X-XiaoSeek-Action") == "start")) ||
			r.Header.Get("Sec-Fetch-Site") == "cross-site" {
			http.Error(w, "forbidden", 403)
			return
		}
		if r.ContentLength != 0 || len(r.TransferEncoding) > 0 {
			http.Error(w, "no parameters accepted", 400)
			return
		}
		if !s.start() {
			http.Error(w, "启动请求未完成", 503)
			return
		}
		if src == origin {
			http.Redirect(w, r, "/", http.StatusSeeOther)
			return
		}
		w.WriteHeader(http.StatusAccepted)
		fmt.Fprintln(w, "已请求启动 XiaoSeek")
	default:
		http.NotFound(w, r)
	}
}

func main() {
	if len(os.Args) != 2 {
		os.Exit(2)
	}
	cfg, err := readConfig(os.Args[1])
	if err != nil {
		fmt.Fprintln(os.Stderr, "config unavailable")
		os.Exit(2)
	}
	ctx, cancel := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	defer cancel()
	acks := make(chan bool)
	go func() {
		scan := bufio.NewScanner(os.Stdin)
		for scan.Scan() {
			select {
			case acks <- scan.Text() == "OK":
			case <-ctx.Done():
				return
			}
		}
		cancel() // The Android foreground service owns this pipe.
	}()
	var launchMu sync.Mutex
	var last time.Time
	h := &history{}
	go h.collect(ctx)
	serve := recovery{config: cfg, logs: h, start: func() bool {
		launchMu.Lock()
		defer launchMu.Unlock()
		if time.Since(last) < 2*time.Second {
			return true
		} // Coalesce double taps.
		if _, err := fmt.Fprintln(os.Stdout, "START_XIAOSEEK"); err != nil {
			return false
		}
		select {
		case ok := <-acks:
			if ok {
				last = time.Now()
			}
			return ok
		case <-ctx.Done():
			return false
		case <-time.After(5 * time.Second):
			cancel()
			return false
		}
	}}
	srv := &http.Server{Handler: serve, ReadHeaderTimeout: 3 * time.Second, ReadTimeout: 5 * time.Second, WriteTimeout: 5 * time.Second, IdleTimeout: 8 * time.Second, MaxHeaderBytes: 4096, ErrorLog: log.New(io.Discard, "", 0)}
	context.AfterFunc(ctx, func() { _ = srv.Close() })
	for ctx.Err() == nil {
		ln, err := net.Listen("tcp4", cfg.listen.String())
		if err == nil {
			h.add("独立恢复服务已就绪")
			_ = srv.Serve(ln)
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(2 * time.Second):
		}
	}
}
