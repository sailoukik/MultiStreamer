//go:build linux || (windows && cgo)

package gst

/*
#include <gst/gst.h>
*/
import "C"

import (
	"fmt"
	"unsafe"
)

// Format is a kind of music and why it cannot be played, if it cannot.
type Format struct {
	Name string
	Err  error
}

// Version names the GStreamer in use.
func Version() string {
	initGStreamer()
	s := C.gst_version_string()
	defer C.g_free(C.gpointer(unsafe.Pointer(s)))
	return C.GoString((*C.char)(s))
}

// Formats checks that the parts that play each kind of music are there.
func Formats() []Format {
	needs := []struct {
		name string
		any  [][]string // each group needs one of its elements
	}{
		{"FLAC", [][]string{{"flacparse"}, {"flacdec", "avdec_flac"}}},
		{"MP3", [][]string{{"mpegaudioparse"}, {"mpg123audiodec", "avdec_mp3"}}},
		{"AAC and ALAC (M4A)", [][]string{{"qtdemux"}, {"avdec_aac", "faad", "fdkaacdec"}, {"avdec_alac"}}},
		{"WAV", [][]string{{"wavparse"}}},
		{"AIFF", [][]string{{"aiffparse", "avdemux_aiff"}}},
		{"OGG", [][]string{{"oggdemux"}, {"vorbisdec"}, {"opusdec"}}},
		{"streams", [][]string{{"souphttpsrc"}, {"matroskademux"}, {"opusdec"}}},
		{"equalizer and volume", [][]string{{"equalizer-10bands", "identity"}, {"volume"}}},
	}
	out := make([]Format, 0, len(needs))
	for _, n := range needs {
		f := Format{Name: n.name}
		for _, group := range n.any {
			found := false
			for _, e := range group {
				found = found || hasElement(e)
			}
			if !found && f.Err == nil {
				f.Err = fmt.Errorf("the GStreamer element %s is missing", group[0])
			}
		}
		out = append(out, f)
	}
	return out
}
