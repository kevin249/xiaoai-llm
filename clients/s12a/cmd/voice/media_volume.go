package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"os/exec"
	"strconv"
	"time"
)

func readMediaPercent() (int, error) { return playerVolume(false) }

func playerVolume(original bool) (int, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	b, err := exec.CommandContext(ctx, "/bin/ubus", "-t", "1", "call", "mediaplayer", "player_get_context").Output()
	if err != nil {
		return 0, err
	}
	var res struct {
		Code *int
		Info json.RawMessage
	}
	if json.Unmarshal(b, &res) != nil || res.Code == nil || *res.Code != 0 || len(res.Info) == 0 {
		return 0, errors.New("invalid player status")
	}
	v := res.Info
	if v[0] == '"' {
		var info string
		if err := json.Unmarshal(v, &info); err != nil {
			return 0, err
		}
		v = []byte(info)
	}
	var level struct {
		Volume *int
		Origin *int `json:"origin_volume"`
	}
	if json.Unmarshal(v, &level) != nil || level.Volume == nil || *level.Volume < 0 || *level.Volume > 100 {
		return 0, errors.New("missing media volume percent")
	}
	if original && level.Origin != nil && *level.Origin >= 0 && *level.Origin <= 100 {
		return *level.Origin, nil
	}
	return *level.Volume, nil
}

func saveMediaPercent(path string) error {
	level, err := playerVolume(true)
	if err != nil {
		return err
	}
	if err = os.WriteFile(path+".new", []byte(strconv.Itoa(level)), 0600); err != nil {
		return err
	}
	return os.Rename(path+".new", path)
}

// The player caches its own logical volume when PNS wakes. Restoring ALSA
// alone leaves its next restorePlayVolume free to write zero back.
func restoreMediaPercent(path string) error {
	b, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	level, err := strconv.Atoi(string(b))
	if err != nil || level < 0 || level > 100 {
		return errors.New("invalid saved media volume")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	payload := fmt.Sprintf(`{"volume":%d,"media":"app_ios","unit":"percent","beep":0}`, level)
	out, err := exec.CommandContext(ctx, "/bin/ubus", "-t", "2", "call", "mediaplayer", "player_set_volume", payload).Output()
	if err != nil {
		return err
	}
	var reply struct{ Code *int }
	if json.Unmarshal(out, &reply) != nil || reply.Code == nil || *reply.Code != 0 {
		return errors.New("media volume restore rejected")
	}
	got, err := readMediaPercent()
	if err != nil {
		return err
	}
	if got != level {
		return fmt.Errorf("media volume restored to %d, expected %d", got, level)
	}
	log.Printf("dialog media volume restored percent=%d", level)
	return os.Remove(path)
}
