//go:build linux || (windows && cgo)

package gst

/*
#cgo pkg-config: gstreamer-1.0
#include <gst/gst.h>
#include <stdlib.h>

static GstElement* multistreamer_measure_open(const char* uri, GstElement** sink) {
    GstElement* p = gst_parse_launch(
        "uridecodebin name=src expose-all-streams=false caps=audio/x-raw ! audioconvert ! "
        "audio/x-raw,format=F32LE,layout=interleaved ! appsink name=out sync=false max-buffers=8", NULL);
    if (!p) return NULL;
    GstElement* src = gst_bin_get_by_name(GST_BIN(p), "src");
    *sink = gst_bin_get_by_name(GST_BIN(p), "out");
    if (!src || !*sink) {
        if (src) gst_object_unref(src);
        if (*sink) gst_object_unref(*sink);
        gst_object_unref(p);
        return NULL;
    }
    g_object_set(G_OBJECT(src), "uri", uri, NULL);
    gst_object_unref(src);
    gst_element_set_state(p, GST_STATE_PLAYING);
    return p;
}

static void multistreamer_measure_close(GstElement* p, GstElement* sink) {
    gst_element_set_state(p, GST_STATE_NULL);
    gst_object_unref(sink);
    gst_object_unref(p);
}

// Returns 1 with a buffer, 0 when none is ready yet, 2 at the end, -1 on error.
static int multistreamer_measure_pull(GstElement* p, GstElement* sink, GstBuffer** buf, int* rate, int* ch) {
    GstSample* s = NULL;
    g_signal_emit_by_name(sink, "try-pull-sample", (guint64)(100 * GST_MSECOND), &s);
    if (!s) {
        GstBus* bus = gst_element_get_bus(p);
        GstMessage* err = gst_bus_pop_filtered(bus, GST_MESSAGE_ERROR);
        gst_object_unref(bus);
        if (err) {
            gst_message_unref(err);
            return -1;
        }
        gboolean eos = FALSE;
        g_object_get(G_OBJECT(sink), "eos", &eos, NULL);
        return eos ? 2 : 0;
    }
    int got = 0;
    GstCaps* caps = gst_sample_get_caps(s);
    GstBuffer* b = gst_sample_get_buffer(s);
    if (caps && b) {
        GstStructure* st = gst_caps_get_structure(caps, 0);
        if (gst_structure_get_int(st, "rate", rate) && gst_structure_get_int(st, "channels", ch)) {
            *buf = gst_buffer_ref(b);
            got = 1;
        }
    }
    gst_sample_unref(s);
    return got;
}

static gsize multistreamer_measure_copy(GstBuffer* b, void* out, gsize n) {
    gsize got = gst_buffer_extract(b, 0, out, n);
    gst_buffer_unref(b);
    return got;
}

// Tags are sticky, so they are all here once the first buffer has arrived.
static gboolean multistreamer_measure_has_gain(GstElement* sink) {
    gboolean found = FALSE;
    GstPad* pad = gst_element_get_static_pad(sink, "sink");
    for (guint i = 0; pad && !found; i++) {
        GstEvent* ev = gst_pad_get_sticky_event(pad, GST_EVENT_TAG, i);
        if (!ev) break;
        GstTagList* tags = NULL;
        gdouble v;
        gst_event_parse_tag(ev, &tags);
        found = tags && (gst_tag_list_get_double(tags, GST_TAG_TRACK_GAIN, &v) ||
                         gst_tag_list_get_double(tags, GST_TAG_ALBUM_GAIN, &v));
        gst_event_unref(ev);
    }
    if (pad) gst_object_unref(pad);
    return found;
}
*/
import "C"

import (
	"context"
	"errors"
	"strings"
	"time"
	"unsafe"

	"github.com/sailoukik/MultiStreamer/internal/loudness"
)

// measureStall is how long decoding may go without producing anything.
const measureStall = 10 * time.Second

// MeasureLoudness decodes a local file and returns the ReplayGain track gain
// (dB) and peak it should have. ok is false when it has nothing to add: the file
// carries its own gain tags, or it is silent.
func MeasureLoudness(ctx context.Context, uri string) (gain, peak float64, ok bool, err error) {
	if !strings.HasPrefix(uri, "file://") || !isAllowedPlayURI(uri) {
		return 0, 0, false, errors.New("gst: only local files can be measured")
	}
	initGStreamer()
	cs := C.CString(uri)
	defer C.free(unsafe.Pointer(cs))
	var sink *C.GstElement
	p := C.multistreamer_measure_open(cs, &sink) //nolint:gocritic // false positive on the CGO wrapper
	if p == nil {
		return 0, 0, false, errors.New("gst: cannot build the loudness pipeline")
	}
	defer C.multistreamer_measure_close(p, sink)
	var (
		m        *loudness.Meter
		samples  []float32
		fmtRate  C.int
		fmtCh    C.int
		progress = time.Now()
	)
	for {
		if err := ctx.Err(); err != nil {
			return 0, 0, false, err
		}
		var buf *C.GstBuffer
		var rate, ch C.int
		switch C.multistreamer_measure_pull(p, sink, &buf, &rate, &ch) { //nolint:gocritic // false positive on the CGO wrapper
		case -1:
			return 0, 0, false, errors.New("gst: cannot decode the file")
		case 0:
			if time.Since(progress) > measureStall {
				return 0, 0, false, errors.New("gst: decoding stalled")
			}
			continue
		case 2:
			if m == nil {
				return 0, 0, false, errors.New("gst: no audio in the file")
			}
			level, peak, ok := m.Result()
			return loudness.TargetLUFS - level, peak, ok, nil
		}
		progress = time.Now()
		n := int(C.gst_buffer_get_size(buf)) / 4
		if cap(samples) < n+1 {
			samples = make([]float32, n+1) // never empty, so &samples[0] is valid
		}
		samples = samples[:n+1]
		C.multistreamer_measure_copy(buf, unsafe.Pointer(&samples[0]), C.gsize(4*n)) //nolint:gosec // the slice holds n samples
		if m == nil {
			if C.multistreamer_measure_has_gain(sink) != 0 {
				return 0, 0, false, nil
			}
			fmtRate, fmtCh = rate, ch
			if m = loudness.New(int(rate), int(ch)); m == nil {
				return 0, 0, false, errors.New("gst: unsupported audio format")
			}
		}
		if rate != fmtRate || ch != fmtCh {
			return 0, 0, false, errors.New("gst: the audio format changes midway")
		}
		m.Write(samples[:n])
	}
}
