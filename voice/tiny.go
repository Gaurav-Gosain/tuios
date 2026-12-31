//go:build tinyasr && cgo

package voice

/*
#cgo LDFLAGS: -ltinyasr
#cgo linux LDFLAGS: -lm -ldl
#cgo android LDFLAGS: -llog
#include <stdlib.h>
#include <tinyasr.h>
*/
import "C"

import (
	"errors"
	"unsafe"
)

const Available = true

type session struct {
	model *C.tinyasr_models
	live  *C.tinyasr_session
	text  Text
}

// New loads uncompressed TinyASR and Silero files and starts a single-language stream.
func New(model, vad, language string) (Stream, error) {
	a, v, l := C.CString(model), C.CString(vad), C.CString(language)
	defer C.free(unsafe.Pointer(a))
	defer C.free(unsafe.Pointer(v))
	defer C.free(unsafe.Pointer(l))
	var buf [512]C.char
	m := C.tinyasr_load_file(a, v, &buf[0], 512)
	if m == nil {
		return nil, errors.New(C.GoString(&buf[0]))
	}
	live := C.tinyasr_session_new(m, l, nil, 4, 0, &buf[0], 512)
	if live == nil {
		C.tinyasr_free(m)
		return nil, errors.New(C.GoString(&buf[0]))
	}
	return &session{model: m, live: live}, nil
}

func (s *session) Push(pcm []float32) (Text, error) {
	if s.live == nil {
		return s.text, ErrUnavailable
	}
	if len(pcm) == 0 {
		return s.text, nil
	}
	return s.text.apply(C.GoString(C.tinyasr_session_push(s.live, (*C.float)(unsafe.Pointer(&pcm[0])), C.size_t(len(pcm)))))
}

func (s *session) Finish() (Text, error) {
	if s.live == nil {
		return s.text, ErrUnavailable
	}
	defer s.Close()
	return s.text.apply(C.GoString(C.tinyasr_session_finish(s.live)))
}

func (s *session) Close() {
	if s.live != nil {
		C.tinyasr_session_free(s.live)
		C.tinyasr_free(s.model)
		s.live = nil
		s.model = nil
	}
}
