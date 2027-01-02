//go:build windows && cgo

package browserless

/*
#cgo windows LDFLAGS: -lmfuuid -lole32 -lwinmm -static-libgcc -static-libstdc++ -Wl,-Bstatic -lstdc++ -lwinpthread -Wl,-Bdynamic
#include "sink_windows.h"
#include <stdlib.h>

extern void multistreamerWinOnEOS(uintptr_t userData);
extern void multistreamerWinOnError(uintptr_t userData, char* errMsg);
extern void multistreamerWinOnStreamStart(uintptr_t userData, char* uri);

static inline multistreamer_winsink_t multistreamer_create_win_sink(uintptr_t userData) {
    return multistreamer_winsink_create(userData, multistreamerWinOnEOS, multistreamerWinOnError, multistreamerWinOnStreamStart);
}
*/
import "C"

import (
	"errors"
	"runtime/cgo"
	"sync"
	"time"
	"unsafe"
)

// windowsAudioSink plays the loopback AAC stream with Media Foundation and
// waveOut (see sink_windows.cpp).
type windowsAudioSink struct {
	mu            sync.Mutex
	handle        C.multistreamer_winsink_t
	cgoH          cgo.Handle
	onEOS         func()
	onError       func(error)
	onStreamStart func(string)
}

func newAudioSink() (audioSink, error) {
	s := &windowsAudioSink{}
	h := cgo.NewHandle(s)
	s.cgoH = h

	handle := C.multistreamer_create_win_sink(C.uintptr_t(h))
	if handle == nil {
		h.Delete()
		return nil, errors.New("failed to create Windows audio sink")
	}
	s.handle = handle
	return s, nil
}

// sinkFromHandle resolves a callback's handle. The native threads can fire a
// callback just as Destroy deletes the handle, so a stale handle is not an error.
func sinkFromHandle(userData C.uintptr_t) (s *windowsAudioSink) {
	defer func() { _ = recover() }()
	s, _ = cgo.Handle(userData).Value().(*windowsAudioSink)
	return s
}

//export multistreamerWinOnEOS
func multistreamerWinOnEOS(userData C.uintptr_t) {
	s := sinkFromHandle(userData)
	if s == nil {
		return
	}
	s.mu.Lock()
	cb := s.onEOS
	s.mu.Unlock()
	if cb != nil {
		go cb()
	}
}

//export multistreamerWinOnError
func multistreamerWinOnError(userData C.uintptr_t, cErrMsg *C.char) {
	msg := C.GoString(cErrMsg)
	s := sinkFromHandle(userData)
	if s == nil {
		return
	}
	s.mu.Lock()
	cb := s.onError
	s.mu.Unlock()
	if cb != nil {
		go cb(errors.New(msg))
	}
}

//export multistreamerWinOnStreamStart
func multistreamerWinOnStreamStart(userData C.uintptr_t, cURI *C.char) {
	uri := C.GoString(cURI)
	s := sinkFromHandle(userData)
	if s == nil {
		return
	}
	s.mu.Lock()
	cb := s.onStreamStart
	s.mu.Unlock()
	if cb != nil {
		go cb(uri)
	}
}

func (s *windowsAudioSink) PlayURI(uri string) {
	cs := C.CString(uri)
	defer C.free(unsafe.Pointer(cs))
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.handle != nil {
		C.multistreamer_winsink_play_uri(s.handle, cs)
	}
}

func (s *windowsAudioSink) SetNextURI(uri string) {
	var cs *C.char
	if uri != "" {
		cs = C.CString(uri)
		defer C.free(unsafe.Pointer(cs))
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.handle != nil {
		C.multistreamer_winsink_set_next_uri(s.handle, cs)
	}
}

func (s *windowsAudioSink) OnStreamStart(fn func(string)) {
	s.mu.Lock()
	s.onStreamStart = fn
	s.mu.Unlock()
}
func (s *windowsAudioSink) Play() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.handle != nil {
		C.multistreamer_winsink_play(s.handle)
	}
}

func (s *windowsAudioSink) Pause() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.handle != nil {
		C.multistreamer_winsink_pause(s.handle)
	}
}

func (s *windowsAudioSink) Stop() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.handle != nil {
		C.multistreamer_winsink_stop(s.handle)
	}
}

// Seek seeks within the active session when backed by a seekable local file;
// for loopback AAC streams the player restarts at ?start_seg=N instead.
func (s *windowsAudioSink) Seek(d time.Duration) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.handle != nil {
		C.multistreamer_winsink_seek(s.handle, C.double(d.Seconds()))
	}
}

func (s *windowsAudioSink) SetVolume(v float64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.handle != nil {
		C.multistreamer_winsink_set_volume(s.handle, C.double(v))
	}
}

func (s *windowsAudioSink) SetEqualizer(gains []float64) {
	if len(gains) == 0 {
		return
	}
	cg := make([]C.double, len(gains))
	for i, g := range gains {
		cg[i] = C.double(g)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.handle != nil {
		C.multistreamer_winsink_set_eq(s.handle, &cg[0], C.int(len(cg)))
	}
}

func (s *windowsAudioSink) Position() time.Duration {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.handle == nil {
		return 0
	}
	sec := float64(C.multistreamer_winsink_position(s.handle))
	return time.Duration(sec * float64(time.Second))
}

func (s *windowsAudioSink) OnEOS(fn func()) {
	s.mu.Lock()
	s.onEOS = fn
	s.mu.Unlock()
}

func (s *windowsAudioSink) OnError(fn func(error)) {
	s.mu.Lock()
	s.onError = fn
	s.mu.Unlock()
}

func (s *windowsAudioSink) Destroy() {
	s.mu.Lock()
	handle := s.handle
	s.handle = nil
	s.mu.Unlock()
	if handle != nil {
		C.multistreamer_winsink_destroy(handle)
		s.cgoH.Delete()
	}
}
