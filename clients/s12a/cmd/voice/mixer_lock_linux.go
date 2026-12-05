package main

import (
	"fmt"
	"os"
	"syscall"
	"unsafe"
)

// mediaplayer restores mysoftvol when it starts native TTS. Reserve only
// the two muted ALSA elements; Master and the independent model PCM stay live.
func lockMutedMixer() (*os.File, error) {
	f, err := os.OpenFile("/dev/snd/controlC0", os.O_RDWR, 0)
	if err != nil {
		return nil, err
	}
	for _, name := range []string{"mysoftvol", "notifyvol"} {
		// Linux sound/asound.h: snd_ctl_elem_id, interface MIXER (2).
		id := struct {
			NumID, Interface, Device, Subdevice uint32
			Name                                [44]byte
			Index                               uint32
		}{Interface: 2}
		copy(id.Name[:], name)
		const lock = (1 << 30) | (unsafe.Sizeof(id) << 16) | ('U' << 8) | 0x14
		_, _, errno := syscall.Syscall(syscall.SYS_IOCTL, f.Fd(), lock, uintptr(unsafe.Pointer(&id)))
		if errno != 0 {
			f.Close()
			return nil, fmt.Errorf("lock %s: %w", name, errno)
		}
		// Detect a firmware write racing the initial mute before the lock.
		level, err := (&s12aVolume{control: name}).level()
		if err != nil || level != (masterLevels{}) {
			f.Close()
			return nil, fmt.Errorf("cannot confirm muted %s after locking: levels=%v err=%v", name, level, err)
		}
	}
	return f, nil
}
