//go:build tinyasr && cgo

// Command wordbench replays a directory of 16 kHz mono PCM files.
package main

/*
#cgo LDFLAGS: -ltinyasr
#cgo linux LDFLAGS: -lm -ldl
#include <stdlib.h>
#include <tinyasr.h>
*/
import "C"

import (
	"encoding/binary"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"unsafe"
)

const project = "Codex reviewer staging hotfix main main.go app.go server.go client.go README.md go.mod config.yaml test.json Dockerfile StartServer parseConfig LoadFile userID"
const tools = "tuios goroutine git rebase GitHub Docker Kubernetes npm pytest curl Vim Python JSON YAML Redis Linux Android"

type word struct {
	Text string
	Join bool
}

func appendWords(s string, ws []word) string {
	for _, w := range ws {
		if s != "" && !w.Join {
			s += " "
		}
		s += w.Text
	}
	return s
}

func recognize(m *C.tinyasr_models, audio []float32, bias bool) (string, string) {
	var err [512]C.char
	lang := C.CString("en")
	defer C.free(unsafe.Pointer(lang))
	s := C.tinyasr_session_new(m, lang, nil, 4, 0, &err[0], 512)
	if s == nil {
		panic(C.GoString(&err[0]))
	}
	defer C.tinyasr_session_free(s)
	if bias {
		t, d := C.CString(project), C.CString(tools)
		C.tinyasr_session_set_context(s, t, d, nil, 1.3)
		C.free(unsafe.Pointer(t))
		C.free(unsafe.Pointer(d))
	}
	var settled, partial string
	apply := func(data *C.char) {
		var events []struct {
			Type              string
			Words, Open, Tail []word
		}
		if e := json.Unmarshal([]byte(C.GoString(data)), &events); e != nil {
			panic(e)
		}
		for _, ev := range events {
			switch ev.Type {
			case "commit":
				settled = appendWords(settled, ev.Words)
			case "partial":
				partial = appendWords(settled, append(ev.Open, ev.Tail...))
			}
		}
	}
	for len(audio) > 0 {
		n := min(320, len(audio))
		apply(C.tinyasr_session_push(s, (*C.float)(&audio[0]), C.size_t(n)))
		audio = audio[n:]
	}
	last := partial
	apply(C.tinyasr_session_finish(s))
	return settled, last
}

func replay(m *C.tinyasr_models, file string) {
	raw, e := os.ReadFile(file + ".pcm")
	if e != nil {
		panic(e)
	}
	pcm := make([]float32, len(raw)/2)
	for i := range pcm {
		pcm[i] = float32(int16(binary.LittleEndian.Uint16(raw[2*i:]))) / 32768
	}
	base, alt := recognize(m, pcm, false)
	hints, _ := recognize(m, pcm, true)
	data, e := json.Marshal(map[string]string{"base": base, "alt": alt, "bias": hints})
	if e != nil {
		panic(e)
	}
	if e = os.WriteFile(file+".asr", data, 0600); e != nil {
		panic(e)
	}
}

func main() {
	if len(os.Args) != 2 {
		panic("Give the folder with the two models.")
	}
	a, b := C.CString(filepath.Join(os.Args[1], "en-ru-uk.tzf")), C.CString(filepath.Join(os.Args[1], "silero_vad.onnx"))
	defer C.free(unsafe.Pointer(a))
	defer C.free(unsafe.Pointer(b))
	var err [512]C.char
	m := C.tinyasr_load_file(a, b, &err[0], 512)
	if m == nil {
		panic(C.GoString(&err[0]))
	}
	defer C.tinyasr_free(m)
	jobs := make(chan string)
	var wg sync.WaitGroup
	for range 2 {
		wg.Go(func() {
			for f := range jobs {
				replay(m, f)
			}
		})
	}
	files, e := filepath.Glob("*.pcm")
	if e != nil {
		panic(e)
	}
	for i, f := range files {
		name := f[:len(f)-4]
		if _, e := os.Stat(name + ".asr"); os.IsNotExist(e) {
			jobs <- name
		}
		if i%50 == 0 {
			fmt.Println(i, len(files))
		}
	}
	close(jobs)
	wg.Wait()
}
