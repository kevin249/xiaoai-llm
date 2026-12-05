package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"time"
)

var speechPath = regexp.MustCompile(`^/api/tts_proxy/[A-Za-z0-9._-]+\.wav$`)

func (d *modelDialog) playRated(ctx context.Context, path string, rate int) error {
	if !speechPath.MatchString(path) || rate < 5 || rate > 15 {
		return errors.New("invalid speech receipt")
	}
	u, err := url.Parse(d.endpoint)
	if err != nil {
		return err
	}
	u.Path, u.RawPath, u.RawQuery = path, "", ""
	req, err := http.NewRequestWithContext(ctx, "GET", u.String(), nil)
	if err != nil {
		return err
	}
	client := http.Client{Timeout: 90 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := client.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return errors.New("speech download failed")
	}
	f, err := os.CreateTemp(d.audioDir, "model-speech-*.wav")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	const limit = 48 << 20
	n, copyErr := io.Copy(f, io.LimitReader(res.Body, limit+1))
	closeErr := f.Close()
	if copyErr != nil || closeErr != nil || n < 44 || n > limit {
		return errors.New("invalid speech file")
	}
	conn, err := (&net.Dialer{}).DialContext(ctx, "unix", "@"+os.Getenv("XIAOSEEK_SPEECH_SOCKET"))
	if err != nil {
		return err
	}
	defer conn.Close()
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stop()
	if _, err := fmt.Fprintf(conn, "%s\n%d\n", filepath.Base(f.Name()), rate); err != nil {
		return err
	}
	log.Printf("dialog rated playback speed=%.1fx", float64(rate)/10)
	var result [1]byte
	if _, err := io.ReadFull(conn, result[:]); err != nil {
		return err
	}
	if result[0] != 1 {
		return errors.New("speaker rejected speech playback")
	}
	return nil
}
