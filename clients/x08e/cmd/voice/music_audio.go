// Public adaptation: configurable room routing and deployment-neutral packaging.
package main

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"log"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

const nativePlayer = "com.xiaomi.micolauncher"

func audioOp(args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "/system/bin/cmd", append([]string{"appops"}, args...)...).CombinedOutput()
	return strings.TrimSpace(string(out)), err
}

func restoreMusicAudio(path string) error {
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	mode := string(data)
	if mode != "allow" && mode != "default" {
		return fmt.Errorf("invalid saved playback mode")
	}
	if _, err := audioOp("set", nativePlayer, "PLAY_AUDIO", mode); err != nil {
		return err
	}
	return os.Remove(path)
}

// This separate process gets EOF if the listener dies. It also has its own
// deadline, so native sound does not depend on a reply from the music server.
func guardMusicAudio(dir string) error {
	if name := os.Getenv("X08E_MUSIC_FOCUS"); name != "" {
		// The Android service holds focus on behalf of the player for this connection.
		conn, err := net.DialTimeout("unix", "@"+name, time.Second)
		if err != nil {
			return err
		}
		defer conn.Close()
		_ = conn.SetDeadline(time.Now().Add(2 * time.Second))
		var status [1]byte
		if _, err := io.ReadFull(conn, status[:]); err != nil || status[0] != 1 {
			return fmt.Errorf("Android music focus unavailable")
		}
		fmt.Println("ready")
		done := make(chan struct{})
		go func() { _, _ = io.Copy(io.Discard, os.Stdin); close(done) }()
		select {
		case <-done:
		case <-time.After(18 * time.Second):
		}
		return nil
	}
	path := filepath.Join(dir, "native-playback.restore")
	if err := restoreMusicAudio(path); err != nil {
		return err
	}
	out, err := audioOp("get", nativePlayer, "PLAY_AUDIO")
	if err != nil {
		return err
	}
	mode := "allow" // PLAY_AUDIO is allowed when the operation has never been set.
	if out != "No operations." {
		_, rest, ok := strings.Cut(out, "PLAY_AUDIO: ")
		if !ok {
			return fmt.Errorf("unknown playback setting")
		}
		mode = strings.TrimSpace(strings.SplitN(rest, ";", 2)[0])
	}
	switch mode {
	case "allow", "default":
		if err := os.WriteFile(path+".new", []byte(mode), 0600); err != nil {
			return err
		}
		if err := os.Rename(path+".new", path); err != nil {
			return err
		}
		defer func() {
			for i := 0; i < 3; i++ {
				if err := restoreMusicAudio(path); err == nil {
					log.Print("native playback restored")
					return
				}
				time.Sleep(200 * time.Millisecond)
			}
			log.Print("native playback recovery pending")
		}()
		if _, err := audioOp("set", nativePlayer, "PLAY_AUDIO", "ignore"); err != nil {
			return err
		}
	case "ignore", "deny":
		// Leave an existing user restriction in place.
	default:
		return fmt.Errorf("unrecognized playback mode")
	}
	fmt.Println("ready")
	done := make(chan struct{})
	go func() {
		_, _ = io.Copy(io.Discard, os.Stdin)
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(18 * time.Second):
	}
	return nil
}

type musicGuard struct {
	command *exec.Cmd
	input   io.WriteCloser
}

func (g *musicGuard) stop() {
	if g.command != nil {
		g.input.Close()
		g.command.Wait()
		g.command = nil
	}
}

func (g *musicGuard) start(dir string) error {
	g.stop()
	cmd := exec.Command("/proc/self/exe", "--music-audio", dir)
	cmd.Stderr = os.Stderr
	input, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		input.Close()
		return err
	}
	if err := cmd.Start(); err != nil {
		input.Close()
		return err
	}
	g.command, g.input = cmd, input
	line, err := bufio.NewReader(out).ReadString('\n')
	if err != nil || strings.TrimSpace(line) != "ready" {
		g.stop()
		return fmt.Errorf("native playback guard failed")
	}
	return nil
}
