package app

import (
	"crypto/rand"
	"encoding/hex"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"time"
)

const kittyMediumProbeID = 5

const kittyTempMediumMin = 32 << 10

const kittyTempMediumTTL = 30 * time.Second

const kittyTempMediumPrefix = "tty-graphics-protocol-tuios-"

type kittyTempFile struct {
	path string
	at   time.Time
}

var kittyTempMedia struct {
	mu    sync.Mutex
	files []kittyTempFile
}

func kittyTempName() string {
	var b [12]byte
	_, _ = rand.Read(b[:])
	return kittyTempMediumPrefix + hex.EncodeToString(b[:])
}

func createKittyMedium(medium byte, data []byte) (path, name string, err error) {
	var f *os.File
	switch medium {
	case 's':
		base := kittyTempName()
		path, name = filepath.Join("/dev/shm", base), "/"+base
		f, err = os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	default:
		f, err = os.CreateTemp("", kittyTempMediumPrefix+"*")
		if err == nil {
			path = f.Name()
			name = path
		}
	}
	if err != nil {
		return "", "", err
	}
	_, err = f.Write(data)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		_ = os.Remove(path)
		return "", "", err
	}
	return path, name, nil
}

func writeKittyMediumProbe() (medium byte, path, name string, err error) {
	if runtime.GOOS == "linux" {
		if path, name, err = createKittyMedium('s', []byte{0, 0, 0}); err == nil {
			return 's', path, name, nil
		}
	}
	path, name, err = createKittyMedium('t', []byte{0, 0, 0})
	return 't', path, name, err
}

func writeKittyTempMedium(medium byte, data []byte) (string, bool) {
	now := time.Now()
	sweepKittyTempMedia(now, false)
	path, name, err := createKittyMedium(medium, data)
	if err != nil {
		kittyPassthroughLog("writeKittyTempMedium: %v", err)
		return "", false
	}
	kittyTempMedia.mu.Lock()
	kittyTempMedia.files = append(kittyTempMedia.files, kittyTempFile{path: path, at: now})
	kittyTempMedia.mu.Unlock()
	return name, true
}

// SweepKittyTempMedia removes the image files this process handed to the
// host terminal that are still there. Call it when the client exits.
func SweepKittyTempMedia() { sweepKittyTempMedia(time.Now(), true) }

func sweepKittyTempMedia(now time.Time, all bool) {
	kittyTempMedia.mu.Lock()
	defer kittyTempMedia.mu.Unlock()
	n := 0
	for _, f := range kittyTempMedia.files {
		if !all && now.Sub(f.at) < kittyTempMediumTTL {
			break
		}
		_ = os.Remove(f.path)
		n++
	}
	kittyTempMedia.files = append(kittyTempMedia.files[:0], kittyTempMedia.files[n:]...)
}
