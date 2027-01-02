//go:build windows && cgo

package gst

/*
#include <gst/gst.h>
#include <stdlib.h>

static GList* multistreamer_outputs(void) {
    GstDeviceMonitor* m = gst_device_monitor_new();
    gst_device_monitor_add_filter(m, "Audio/Sink", NULL);
    GList* l = gst_device_monitor_get_devices(m);
    gst_object_unref(m);
    return l;
}

// Fills in what WASAPI says about a device. Returns FALSE for devices of other
// providers and for loopback entries. The caller frees the strings.
static gboolean multistreamer_output_info(GstDevice* d, gchar** id, gchar** name, gboolean* is_default) {
    GstStructure* s = gst_device_get_properties(d);
    if (!s) return FALSE;
    gboolean loopback = FALSE;
    gst_structure_get_boolean(s, "wasapi2.device.loopback", &loopback);
    gboolean ok = !loopback && g_strcmp0(gst_structure_get_string(s, "device.api"), "wasapi2") == 0;
    if (ok) {
        // The entry for the default output points at the real device.
        const gchar* real = gst_structure_get_string(s, "device.actual-id");
        const gchar* real_name = gst_structure_get_string(s, "device.actual-name");
        gst_structure_get_boolean(s, "device.default", is_default);
        *id = g_strdup(real ? real : gst_structure_get_string(s, "device.id"));
        *name = real_name ? g_strdup(real_name) : gst_device_get_display_name(d);
        ok = *id && *name;
    }
    gst_structure_free(s);
    return ok;
}

// The format the output runs at now: bits and rate, or FALSE when it is closed.
static gboolean multistreamer_output_format(GstElement* p, int* bits, int* rate) {
    GstElement* out = NULL;
    g_object_get(G_OBJECT(p), "audio-sink", &out, NULL);
    if (!out) return FALSE;
    gboolean ok = FALSE;
    GstElement* sink = GST_IS_BIN(out) ? gst_bin_get_by_name(GST_BIN(out), "multistreamer-out") : NULL;
    GstPad* pad = sink ? gst_element_get_static_pad(sink, "sink") : NULL;
    GstCaps* caps = pad ? gst_pad_get_current_caps(pad) : NULL;
    if (caps) {
        const GstStructure* s = gst_caps_get_structure(caps, 0);
        const gchar* f = gst_structure_get_string(s, "format");
        while (f && *f && !g_ascii_isdigit(*f)) f++; // S24_32LE, F32LE
        *bits = f ? atoi(f) : 0;
        ok = *bits > 0 && gst_structure_get_int(s, "rate", rate);
        gst_caps_unref(caps);
    }
    if (pad) gst_object_unref(pad);
    if (sink) gst_object_unref(sink);
    gst_object_unref(out);
    return ok;
}
*/
import "C"

import "unsafe"

// Output is a sound device of this computer.
type Output struct {
	ID, Name string
	Default  bool
}

// Outputs lists the sound devices Windows can play to.
func Outputs() []Output {
	initGStreamer()
	var outs []Output
	list := C.multistreamer_outputs()
	for l := list; l != nil; l = l.next {
		d := (*C.GstDevice)(l.data)
		var id, name *C.gchar
		var def C.gboolean
		if C.multistreamer_output_info(d, &id, &name, &def) != 0 { //nolint:gocritic // false positive on the CGO wrapper
			outs = append(outs, Output{ID: C.GoString((*C.char)(id)), Name: C.GoString((*C.char)(name)), Default: def != 0})
		}
		C.g_free(C.gpointer(unsafe.Pointer(id)))
		C.g_free(C.gpointer(unsafe.Pointer(name)))
		C.gst_object_unref(C.gpointer(unsafe.Pointer(d)))
	}
	C.g_list_free(list)
	return outs
}

// OutputFormat returns the bit depth and sample rate the output runs at, or
// zeros while it is closed.
func (p *Player) OutputFormat() (bits, rate int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	var b, r C.int
	if p.pipeline == nil || C.multistreamer_output_format(p.pipeline, &b, &r) == 0 { //nolint:gocritic // false positive on the CGO wrapper
		return 0, 0
	}
	return int(b), int(r)
}
