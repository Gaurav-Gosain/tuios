package app

import (
	"bufio"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/Gaurav-Gosain/tuios/internal/capture"
	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	"tuios.dev/shot"
)

type castFrame struct {
	n    int
	text string
	w, h int
}

func exportCastFrames(castPath, outDir string, settings capture.Settings) (bool, error) {
	f, err := os.Open(castPath) // #nosec G304 - the recording this process wrote
	if err != nil {
		return false, err
	}
	defer f.Close()
	if err := os.MkdirAll(outDir, 0o700); err != nil {
		return false, err
	}
	palette, _ := capture.Palette(settings.ThemeID)

	workers := min(4, max(1, runtime.NumCPU()/2))
	jobs := make(chan castFrame, workers)
	var (
		wg      sync.WaitGroup
		errMu   sync.Mutex
		firstEr error
		noIcons atomic.Bool
	)
	fail := func(err error) {
		errMu.Lock()
		if firstEr == nil {
			firstEr = err
		}
		errMu.Unlock()
	}
	for range workers {
		wg.Go(func() {
			for job := range jobs {
				missing, err := writeCastFramePNG(job, outDir, settings, palette)
				if err != nil {
					fail(err)
				}
				if missing {
					noIcons.Store(true)
				}
			}
		})
	}

	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 1<<20), 64<<20)
	w, h, n := 0, 0, 0
	for line := 0; sc.Scan(); line++ {
		if line == 0 {
			var header struct {
				Width  int `json:"width"`
				Height int `json:"height"`
			}
			if err := jsonx.Unmarshal(sc.Bytes(), &header); err != nil {
				fail(errfmt.Errorf("the cast header: %w", err))
				break
			}
			w, h = header.Width, header.Height
			continue
		}
		var ev [3]json.RawMessage
		if err := jsonx.Unmarshal(sc.Bytes(), &ev); err != nil {
			fail(errfmt.Errorf("line %d of the cast: %w", line+1, err))
			break
		}
		var code, data string
		if jsonx.Unmarshal(ev[1], &code) != nil || jsonx.Unmarshal(ev[2], &data) != nil {
			fail(errfmt.Errorf("line %d of the cast has the wrong types", line+1))
			break
		}
		switch code {
		case "r":
			cw, ch, ok := strings.Cut(data, "x")
			nw, err1 := strconv.Atoi(cw)
			nh, err2 := strconv.Atoi(ch)
			if ok && err1 == nil && err2 == nil {
				w, h = nw, nh
			}
		case "o":
			n++
			text := strings.ReplaceAll(strings.TrimPrefix(data, recordingFrameStart), "\r\n", "\n")
			jobs <- castFrame{n: n, text: text, w: w, h: h}
		}
	}
	close(jobs)
	wg.Wait()
	if err := sc.Err(); err != nil {
		return false, err
	}
	return noIcons.Load(), firstEr
}

func writeCastFramePNG(job castFrame, outDir string, settings capture.Settings, palette *shot.Palette) (bool, error) {
	grid := frameToGrid(job.text, job.w, job.h, palette)
	if grid == nil {
		return false, errors.New("frame " + strconv.Itoa(job.n) + " has no cells")
	}
	frame, _ := capture.Frame(settings, palette, grid, true)
	missing := len(frame.Font.Data) == 0 && shot.HasPrivateUse(grid)
	img, err := shot.Raster(grid, frame)
	if err != nil {
		return missing, err
	}
	data, err := shot.EncodePNG(img)
	if err != nil {
		return missing, err
	}
	return missing, os.WriteFile(filepath.Join(outDir, recordingFrameName(job.n)), data, 0o600)
}
