package main

import (
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Fictional private subnet used only by unit tests; no interface is opened.
const fixture = `{"listen":"172.29.42.11:8008","subnet":"172.29.42.0/24","gateway":"172.29.42.1"}`

func configFile(t *testing.T, data string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "recovery.json")
	if err := os.WriteFile(path, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestInvalidConfig(t *testing.T) {
	for _, data := range []string{"", "{}", fixture + "{}", fixture + strings.Repeat(" ", 4096),
		strings.Replace(fixture, "172.29.42.11:8008", "0.0.0.0:8008", 1),
		strings.Replace(fixture, "172.29.42.11:8008", "[::]:8008", 1),
		strings.Replace(fixture, "8008", "0", 1),
		strings.Replace(fixture, "172.29.42.0/24", "0.0.0.0/0", 1),
		strings.Replace(fixture, "172.29.42.0/24", "172.29.43.0/24", 1),
		strings.Replace(fixture, "172.29.42.0/24", "172.29.42.4/24", 1),
		strings.Replace(fixture, "172.29.42.1\"", "172.29.42.11\"", 1),
		strings.Replace(fixture, "172.29.42.1\"", "172.29.42.255\"", 1),
		strings.Replace(fixture, "gateway", "typo", 1)} {
		if _, err := readConfig(configFile(t, data)); err == nil {
			t.Errorf("accepted invalid config %s", data)
		}
	}
	if _, err := readConfig(filepath.Join(t.TempDir(), "absent")); err == nil {
		t.Fatal("accepted missing config")
	}
}

func TestRoutes(t *testing.T) {
	cfg, err := readConfig(configFile(t, fixture))
	if err != nil {
		t.Fatal(err)
	}
	calls := 0
	s := recovery{config: cfg, logs: &history{}, start: func() bool { calls++; return true }}
	host := cfg.listen.String()
	same := "http://" + host
	peer := "172.29.42.12:99"
	for _, tc := range []struct {
		method, path, from, host, origin, action, body string
		code                                           int
	}{
		{"GET", "/", peer, host, "", "", "", 200},
		{"GET", "/logs", peer, host, "", "", "", 200},
		{"GET", "/logs", "172.29.42.1:99", host, "", "", "", 403},
		{"GET", "/logs", "192.0.2.23:99", host, "", "", "", 403},
		{"GET", "/logs", peer, "example.invalid", "", "", "", 403},
		{"GET", "/start", peer, host, "", "", "", 405},
		{"POST", "/start", peer, host, "https://example.invalid", "", "", 403},
		{"POST", "/start", peer, host, "", "", "", 403},
		{"POST", "/start?other=1", peer, host, same, "", "", 400},
		{"POST", "/start", peer, host, same, "", "target", 400},
		{"POST", "/other", peer, host, same, "", "", 404},
		{"POST", "/start", peer, host, same, "", "", 303},
		{"POST", "/start", peer, host, "", "start", "", 202},
	} {
		r := httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body))
		r.Host, r.RemoteAddr = tc.host, tc.from
		r.Header.Set("Origin", tc.origin)
		r.Header.Set("X-XiaoSeek-Action", tc.action)
		w := httptest.NewRecorder()
		s.ServeHTTP(w, r)
		if w.Code != tc.code {
			t.Errorf("%s %s: %d, want %d", tc.method, tc.path, w.Code, tc.code)
		}
		if tc.path == "/" && !strings.Contains(w.Body.String(), model+" 恢复") {
			t.Fatal("wrong model label")
		}
	}
	if calls != 2 {
		t.Fatalf("unexpected starts: %d", calls)
	}
}

func TestLogFilter(t *testing.T) {
	prefix := "01-01 00:00:00.000 I/"
	keep := prefix + "ActivityManager( 42): Force stopping " + voicePackage + " note=private"
	if got := selectRecord(keep); !strings.Contains(got, voicePackage) || strings.Contains(got, "private") {
		t.Fatal(got)
	}
	if got := selectRecord(prefix + voiceTag + "( 42): music server connected"); got == "" {
		t.Fatal("lifecycle event dropped")
	}
	for _, line := range []string{prefix + voiceTag + "( 42): arbitrary private text", prefix + "ActivityManager( 42): Force stopping " + voicePackage + ".other"} {
		if got := selectRecord(line); got != "" {
			t.Fatalf("unexpected record: %q", got)
		}
	}
}
