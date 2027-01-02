//go:build linux || (windows && cgo)

// Package gst provides a GStreamer-backed audio player for URI-based streams.
// It wraps a playbin (or playbin3 fallback) pipeline via CGO, handling HLS
// manifests, plain HTTPS audio files, and eventual authenticated streams.
package gst

/*
#cgo pkg-config: gstreamer-1.0
#cgo LDFLAGS: -lm
#include <gst/gst.h>
#include <errno.h>
#include <limits.h>
#include <math.h>
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#ifndef G_OS_WIN32
#include <arpa/inet.h>
#include <netinet/in.h>
#include <sys/socket.h>
#include <sys/time.h>
#include <unistd.h>
#endif

#define MULTISTREAMER_EQ_BANDS 10

static const double multistreamer_eq_freqs[MULTISTREAMER_EQ_BANDS] = {
    29.0, 59.0, 119.0, 237.0, 474.0, 947.0, 1889.0, 3770.0, 7523.0, 15011.0
};

typedef struct {
    double b0, b1, b2, a1, a2;
    double z1[2], z2[2];
    gboolean active;
} MultiStreamerBiquad;

static void multistreamer_biquad_design(MultiStreamerBiquad* bq, double fs, double f0, double gain_db) {
    if (!isfinite(fs) || !isfinite(f0) || !isfinite(gain_db) ||
        fabs(gain_db) < 0.01 || fs <= 0.0 || f0 <= 0.0 || f0 >= fs * 0.45) {
        bq->active = FALSE;
        bq->z1[0] = bq->z1[1] = 0.0;
        bq->z2[0] = bq->z2[1] = 0.0;
        return;
    }
    double A = pow(10.0, gain_db / 40.0);
    double w0 = 2.0 * 3.14159265358979323846 * f0 / fs;
    double alpha = sin(w0) / (2.0 * 1.4);
    double cw = cos(w0);
    double a0 = 1.0 + alpha / A;
    bq->b0 = (1.0 + alpha * A) / a0;
    bq->b1 = (-2.0 * cw) / a0;
    bq->b2 = (1.0 - alpha * A) / a0;
    bq->a1 = (-2.0 * cw) / a0;
    bq->a2 = (1.0 - alpha / A) / a0;
    bq->active = TRUE;
}

static inline double multistreamer_biquad_run(MultiStreamerBiquad* bq, double x, int ch) {
    if (!isfinite(x)) x = 0.0;
    double y = bq->b0 * x + bq->z1[ch];
    double z1 = bq->b1 * x - bq->a1 * y + bq->z2[ch];
    double z2 = bq->b2 * x - bq->a2 * y;
    if (!isfinite(y) || !isfinite(z1) || !isfinite(z2)) {
        bq->z1[ch] = 0.0;
        bq->z2[ch] = 0.0;
        return 0.0;
    }
    bq->z1[ch] = z1;
    bq->z2[ch] = z2;
    return y;
}

typedef struct {
    GMutex mu;
    gchar* next_uri;
    gboolean trim_next; // the next stream to start is a whole track
    gboolean trim_cur;  // the current stream's first segment still needs trimming
    guint64 trimmed;    // time cut from earlier streams since the last flush
    gdouble eq_gains[MULTISTREAMER_EQ_BANDS];
    guint32 eq_ver;
    guint32 eq_seen;
    gint eq_rate;
    MultiStreamerBiquad eq_bank[MULTISTREAMER_EQ_BANDS];
    // ReplayGain: mode plus the tags of the stream now passing the filter.
    // rg_volume and rg_format live in the audio-filter bin and are owned by it.
    gint rg_mode; // MULTISTREAMER_RG_*
    gboolean rg_has[4]; // indexed by MULTISTREAMER_RG_TAG_*
    gdouble rg_val[4];
    GstElement* rg_volume;
    GstElement* rg_format;
    // Measured gain and peak for untagged files, by URI. It moves along with the
    // streams: looked up when a URI is loaded, current from its stream start.
    GHashTable* loud;        // gchar* -> gdouble[2]
    gboolean loud_has, loud_next_has;
    gdouble loud_val[2], loud_next_val[2];
    // Crossfade: the current stream's gain runs from 0 to 1 over fade_in, and
    // from 1 to 0 between out_from and out_to, all in stream time.
    gboolean want_float;     // process in 32-bit float even with ReplayGain off
    GstClockTime fade_in, fade_in_next;
    GstClockTime out_from, out_to;
    // Visualizer tap: the latest samples, mixed to mono. NULL while it is off.
    gfloat* tap;
    guint64 tap_n;           // samples written since tap_rate was last set
    gint tap_rate;
    GstClockTime tap_end;    // running time just after the last sample
} MultiStreamerGstState;

enum { MULTISTREAMER_RG_OFF = 0, MULTISTREAMER_RG_TRACK = 1, MULTISTREAMER_RG_ALBUM = 2 };
enum { MULTISTREAMER_RG_TAG_TG = 0, MULTISTREAMER_RG_TAG_TP = 1, MULTISTREAMER_RG_TAG_AG = 2, MULTISTREAMER_RG_TAG_AP = 3 };

// ── Embedded GstElement: multistreamer_aac_parse ────────────────────────────────────
// Parses ADTS AAC frames into raw AAC frames with codec_data (AudioSpecificConfig)
// and TIME segments so decodebin3/playbin3 works without gst-plugins-good's aacparse.

typedef struct {
    GstElement parent;
    GstPad* sinkpad;
    GstPad* srcpad;
    GByteArray* adapter;
    GstEvent* pending_segment;
    gint rate;
    gint channels;
    gboolean caps_set;
    gboolean synced;
    guint8 hdr_proto[4];
    guint64 frames_pushed;
} MultiStreamerAacParse;

typedef struct {
    GstElementClass parent_class;
} MultiStreamerAacParseClass;

static GType multistreamer_aac_parse_get_type(void);
G_DEFINE_TYPE(MultiStreamerAacParse, multistreamer_aac_parse, GST_TYPE_ELEMENT)

// ADTS only. qtdemux hands decodebin3 raw framed AAC for local .m4a files;
// ranked above aacparse, this parser would otherwise be plugged after it,
// find no syncwords, and drop every buffer.
static GstStaticPadTemplate multistreamer_aac_sink_tmpl = GST_STATIC_PAD_TEMPLATE(
    "sink",
    GST_PAD_SINK,
    GST_PAD_ALWAYS,
    GST_STATIC_CAPS("audio/mpeg, mpegversion=(int){ 2, 4 }, stream-format=(string)adts")
);

static GstStaticPadTemplate multistreamer_aac_src_tmpl = GST_STATIC_PAD_TEMPLATE(
    "src",
    GST_PAD_SRC,
    GST_PAD_ALWAYS,
    GST_STATIC_CAPS("audio/mpeg, framed=(boolean)true, mpegversion=(int){ 2, 4 }, stream-format=(string){ raw, adts }")
);

static const int multistreamer_adts_rates[16] = {
    96000, 88200, 64000, 48000, 44100, 32000, 24000, 22050,
    16000, 12000, 11025, 8000, 7350, 0, 0, 0
};

#define MULTISTREAMER_AAC_MAX_ADAPTER (1u << 20)

static GstFlowReturn multistreamer_aac_parse_chain(GstPad* pad, GstObject* parent, GstBuffer* buf) {
    MultiStreamerAacParse* self = (MultiStreamerAacParse*)parent;
    GstMapInfo map;
    if (gst_buffer_map(buf, &map, GST_MAP_READ)) {
        if (map.size > MULTISTREAMER_AAC_MAX_ADAPTER || self->adapter->len > MULTISTREAMER_AAC_MAX_ADAPTER - map.size) {
            gst_buffer_unmap(buf, &map);
            gst_buffer_unref(buf);
            g_byte_array_set_size(self->adapter, 0);
            self->synced = FALSE;
            return GST_FLOW_ERROR;
        }
        g_byte_array_append(self->adapter, map.data, map.size);
        gst_buffer_unmap(buf, &map);
    }
    gst_buffer_unref(buf);

    GstFlowReturn ret = GST_FLOW_OK;
    guint offset = 0;
    guint len = self->adapter->len;
    const guint8* data = self->adapter->data;

    while (offset + 7 <= len) {
        if (data[offset] != 0xFF || (data[offset + 1] & 0xF6) != 0xF0) {
            self->synced = FALSE;
            offset++;
            continue;
        }
        guint hdr_len = (data[offset + 1] & 0x01) ? 7 : 9;
        guint frame_len = ((guint)(data[offset + 3] & 0x03) << 11) |
                          ((guint)data[offset + 4] << 3) |
                          ((guint)(data[offset + 5] >> 5) & 0x07);
        int freq_idx = (data[offset + 2] >> 2) & 0x0F;
        int chan_cfg = ((data[offset + 2] & 0x01) << 2) | ((data[offset + 3] >> 6) & 0x03);
        int rate = multistreamer_adts_rates[freq_idx];
        if (frame_len <= hdr_len || rate <= 0 || chan_cfg == 0) {
            self->synced = FALSE;
            offset++;
            continue;
        }
        if (self->synced &&
            (data[offset + 1] != self->hdr_proto[1] ||
             data[offset + 2] != self->hdr_proto[2] ||
             (data[offset + 3] & 0xFC) != (self->hdr_proto[3] & 0xFC))) {
            self->synced = FALSE;
            offset++;
            continue;
        }
        if (offset + frame_len > len) {
            break;
        }
        // When unsynced, verify that the byte immediately after this candidate
        // frame is another valid ADTS header with matching stream parameters.
        if (!self->synced) {
            if (offset + frame_len + 7 <= len) {
                const guint8* next = data + offset + frame_len;
                if (next[0] != 0xFF ||
                    next[1] != data[offset + 1] ||
                    next[2] != data[offset + 2] ||
                    (next[3] & 0xFC) != (data[offset + 3] & 0xFC)) {
                    offset++;
                    continue;
                }
            } else if (offset > 0) {
                // Wait for more bytes to confirm mid-buffer resync candidate.
                break;
            }
            self->synced = TRUE;
            memcpy(self->hdr_proto, data + offset, 4);
        }

        int profile = ((data[offset + 2] >> 6) & 0x03) + 1;
        int channels = (chan_cfg == 7) ? 8 : chan_cfg;
        if (!self->caps_set || self->rate != rate || self->channels != channels) {
            self->rate = rate;
            self->channels = channels;
            self->caps_set = TRUE;

            guint8 asc[2];
            asc[0] = (guint8)((profile << 3) | ((freq_idx >> 1) & 0x07));
            asc[1] = (guint8)(((freq_idx & 0x01) << 7) | (chan_cfg << 3));
            GstBuffer* codec_buf = gst_buffer_new_allocate(NULL, 2, NULL);
            if (!codec_buf) {
                ret = GST_FLOW_ERROR;
                break;
            }
            gst_buffer_fill(codec_buf, 0, asc, 2);

            GstCaps* caps = gst_caps_new_simple("audio/mpeg",
                "mpegversion", G_TYPE_INT, 4,
                "framed", G_TYPE_BOOLEAN, TRUE,
                "stream-format", G_TYPE_STRING, "raw",
                "rate", G_TYPE_INT, rate,
                "channels", G_TYPE_INT, channels,
                "codec_data", GST_TYPE_BUFFER, codec_buf,
                NULL);
            gst_buffer_unref(codec_buf);
            gst_pad_set_caps(self->srcpad, caps);
            gst_caps_unref(caps);

            if (self->pending_segment) {
                gst_pad_push_event(self->srcpad, self->pending_segment);
                self->pending_segment = NULL;
            } else {
                GstSegment seg;
                gst_segment_init(&seg, GST_FORMAT_TIME);
                gst_pad_push_event(self->srcpad, gst_event_new_segment(&seg));
            }
        }

        guint raw_len = frame_len - hdr_len;
        GstBuffer* out = gst_buffer_new_allocate(NULL, raw_len, NULL);
        if (!out) {
            ret = GST_FLOW_ERROR;
            break;
        }
        gst_buffer_fill(out, 0, data + offset + hdr_len, raw_len);
        GstClockTime pts = gst_util_uint64_scale_int(self->frames_pushed * 1024, GST_SECOND, rate);
        GstClockTime dur = gst_util_uint64_scale_int(1024, GST_SECOND, rate);
        GST_BUFFER_PTS(out) = pts;
        GST_BUFFER_DTS(out) = pts;
        GST_BUFFER_DURATION(out) = dur;
        self->frames_pushed++;

        offset += frame_len;
        ret = gst_pad_push(self->srcpad, out);
        if (ret != GST_FLOW_OK) {
            break;
        }
    }

    if (offset > 0) {
        g_byte_array_remove_range(self->adapter, 0, offset);
    }
    return ret;
}

static gboolean multistreamer_aac_parse_sink_event(GstPad* pad, GstObject* parent, GstEvent* event) {
    MultiStreamerAacParse* self = (MultiStreamerAacParse*)parent;
    switch (GST_EVENT_TYPE(event)) {
    case GST_EVENT_STREAM_START:
        g_byte_array_set_size(self->adapter, 0);
        if (self->pending_segment) {
            gst_event_unref(self->pending_segment);
            self->pending_segment = NULL;
        }
        self->synced = FALSE;
        self->frames_pushed = 0;
        return gst_pad_event_default(pad, parent, event);
    case GST_EVENT_CAPS:
        gst_event_unref(event);
        return TRUE;
    case GST_EVENT_SEGMENT: {
        self->frames_pushed = 0;
        GstSegment seg;
        gst_segment_init(&seg, GST_FORMAT_TIME);
        GstEvent* tev = gst_event_new_segment(&seg);
        gst_event_set_seqnum(tev, gst_event_get_seqnum(event));
        gst_event_unref(event);
        if (self->caps_set) {
            return gst_pad_push_event(self->srcpad, tev);
        }
        if (self->pending_segment) gst_event_unref(self->pending_segment);
        self->pending_segment = tev;
        return TRUE;
    }
    case GST_EVENT_FLUSH_STOP:
        g_byte_array_set_size(self->adapter, 0);
        if (self->pending_segment) {
            gst_event_unref(self->pending_segment);
            self->pending_segment = NULL;
        }
        self->synced = FALSE;
        self->frames_pushed = 0;
        return gst_pad_event_default(pad, parent, event);
    case GST_EVENT_EOS:
        g_byte_array_set_size(self->adapter, 0);
        self->synced = FALSE;
        return gst_pad_event_default(pad, parent, event);
    default:
        return gst_pad_event_default(pad, parent, event);
    }
}

static GstStateChangeReturn multistreamer_aac_parse_change_state(GstElement* element, GstStateChange transition) {
    MultiStreamerAacParse* self = (MultiStreamerAacParse*)element;
    // Deactivate pads in parent_class first so any streaming thread in chain()
    // releases the pad stream lock before parser state is reset.
    GstStateChangeReturn ret = GST_ELEMENT_CLASS(multistreamer_aac_parse_parent_class)->change_state(element, transition);
    if (transition == GST_STATE_CHANGE_PAUSED_TO_READY || transition == GST_STATE_CHANGE_READY_TO_NULL) {
        GST_PAD_STREAM_LOCK(self->sinkpad);
        g_byte_array_set_size(self->adapter, 0);
        if (self->pending_segment) {
            gst_event_unref(self->pending_segment);
            self->pending_segment = NULL;
        }
        self->caps_set = FALSE;
        self->synced = FALSE;
        self->frames_pushed = 0;
        GST_PAD_STREAM_UNLOCK(self->sinkpad);
    }
    return ret;
}

static void multistreamer_aac_parse_finalize(GObject* object) {
    MultiStreamerAacParse* self = (MultiStreamerAacParse*)object;
    if (self->pending_segment) {
        gst_event_unref(self->pending_segment);
        self->pending_segment = NULL;
    }
    if (self->adapter) {
        g_byte_array_free(self->adapter, TRUE);
        self->adapter = NULL;
    }
    G_OBJECT_CLASS(multistreamer_aac_parse_parent_class)->finalize(object);
}

static void multistreamer_aac_parse_class_init(MultiStreamerAacParseClass* klass) {
    GObjectClass* gobject_class = G_OBJECT_CLASS(klass);
    GstElementClass* element_class = GST_ELEMENT_CLASS(klass);
    gobject_class->finalize = multistreamer_aac_parse_finalize;
    element_class->change_state = multistreamer_aac_parse_change_state;
    gst_element_class_add_static_pad_template(element_class, &multistreamer_aac_sink_tmpl);
    gst_element_class_add_static_pad_template(element_class, &multistreamer_aac_src_tmpl);
    gst_element_class_set_static_metadata(element_class,
        "MultiStreamer AAC Parser", "Codec/Parser/Audio",
        "Embedded ADTS AAC frame parser", "multistreamer");
}

static void multistreamer_aac_parse_init(MultiStreamerAacParse* self) {
    self->adapter = g_byte_array_new();
    self->sinkpad = gst_pad_new_from_static_template(&multistreamer_aac_sink_tmpl, "sink");
    gst_pad_set_chain_function(self->sinkpad, multistreamer_aac_parse_chain);
    gst_pad_set_event_function(self->sinkpad, multistreamer_aac_parse_sink_event);
    gst_element_add_pad(GST_ELEMENT(self), self->sinkpad);

    self->srcpad = gst_pad_new_from_static_template(&multistreamer_aac_src_tmpl, "src");
    gst_pad_use_fixed_caps(self->srcpad);
    gst_element_add_pad(GST_ELEMENT(self), self->srcpad);
}

static gboolean multistreamer_uri_is_loopback_http(const gchar* uri) {
    if (!uri || strncmp(uri, "http://", 7) != 0) return FALSE;
    for (const gchar* q = uri; *q != '\0'; ++q) {
        if ((unsigned char)*q < 0x20 || (unsigned char)*q == 0x7f) return FALSE;
    }
    const gchar* hp = uri + 7;
    const gchar* auth_end = hp;
    while (*auth_end != '\0' && *auth_end != '/' && *auth_end != '?' && *auth_end != '#') {
        if (*auth_end == '@') return FALSE;
        auth_end++;
    }
    size_t auth_len = (size_t)(auth_end - hp);
    if (auth_len == 0 || auth_len >= 128) return FALSE;

    char hostport[128];
    memcpy(hostport, hp, auth_len);
    hostport[auth_len] = '\0';

    char* colon = strchr(hostport, ':');
    if (colon) {
        *colon = '\0';
        const char* port_str = colon + 1;
        if (port_str[0] == '\0') return FALSE;
        char* endptr = NULL;
        errno = 0;
        long port = strtol(port_str, &endptr, 10);
        if (errno != 0 || !endptr || *endptr != '\0' || port <= 0 || port > 65535) {
            return FALSE;
        }
    }
    return strcmp(hostport, "127.0.0.1") == 0 || g_ascii_strcasecmp(hostport, "localhost") == 0;
}

// multistreamer_uri_is_seekable reports whether a loopback URI is served by a relay that
// supports byte ranges, marked by a path under /range/.
static gboolean multistreamer_uri_is_seekable(const gchar* uri) {
    const gchar* path = strncmp(uri, "http://", 7) == 0 ? strchr(uri + 7, '/') : NULL;
    return path && g_str_has_prefix(path, "/range/");
}

// Windows cannot hand a socket to fdsrc. Its streams all come from relays under
// /range/, which souphttpsrc reads.
#ifndef G_OS_WIN32
// ── Embedded GstElement: multistreamer_http_src ─────────────────────────────────────
// Connects to the local loopback HTTP stream server and streams the response
// body through coreelements' fdsrc, removing any dependency on souphttpsrc.

typedef struct {
    GstBin parent;
    GstElement* fdsrc;
    gchar* uri;
    int sock_fd;
} MultiStreamerHttpSrc;

typedef struct {
    GstBinClass parent_class;
} MultiStreamerHttpSrcClass;

static void multistreamer_http_src_uri_handler_init(gpointer g_iface, gpointer iface_data);
static GType multistreamer_http_src_get_type(void);

G_DEFINE_TYPE_WITH_CODE(MultiStreamerHttpSrc, multistreamer_http_src, GST_TYPE_BIN,
    G_IMPLEMENT_INTERFACE(GST_TYPE_URI_HANDLER, multistreamer_http_src_uri_handler_init))

static GstStaticPadTemplate multistreamer_http_src_tmpl = GST_STATIC_PAD_TEMPLATE(
    "src",
    GST_PAD_SRC,
    GST_PAD_ALWAYS,
    GST_STATIC_CAPS_ANY
);

static GstURIType multistreamer_http_src_uri_get_type(GType type) {
    return GST_URI_SRC;
}

static const gchar* const* multistreamer_http_src_uri_get_protocols(GType type) {
    static const gchar* protocols[] = {"http", NULL};
    return protocols;
}

static gchar* multistreamer_http_src_uri_get_uri(GstURIHandler* handler) {
    MultiStreamerHttpSrc* self = (MultiStreamerHttpSrc*)handler;
    GST_OBJECT_LOCK(self);
    gchar* r = g_strdup(self->uri);
    GST_OBJECT_UNLOCK(self);
    return r;
}

static gboolean multistreamer_http_src_uri_set_uri(GstURIHandler* handler, const gchar* uri, GError** error) {
    if (uri && !multistreamer_uri_is_loopback_http(uri)) {
        if (error) {
            g_set_error_literal(error, GST_URI_ERROR, GST_URI_ERROR_BAD_URI,
                "multistreamerhttpsrc handles only loopback http URIs");
        }
        return FALSE;
    }
    // This source cannot seek. Refusing /range/ paths makes playbin fall back to
    // souphttpsrc, which can.
    if (uri && multistreamer_uri_is_seekable(uri)) {
        if (error) {
            g_set_error_literal(error, GST_URI_ERROR, GST_URI_ERROR_BAD_URI,
                "multistreamerhttpsrc cannot serve seekable streams");
        }
        return FALSE;
    }
    MultiStreamerHttpSrc* self = (MultiStreamerHttpSrc*)handler;
    GST_OBJECT_LOCK(self);
    g_free(self->uri);
    self->uri = g_strdup(uri);
    GST_OBJECT_UNLOCK(self);
    return TRUE;
}

static void multistreamer_http_src_uri_handler_init(gpointer g_iface, gpointer iface_data) {
    GstURIHandlerInterface* iface = (GstURIHandlerInterface*)g_iface;
    iface->get_type = multistreamer_http_src_uri_get_type;
    iface->get_protocols = multistreamer_http_src_uri_get_protocols;
    iface->get_uri = multistreamer_http_src_uri_get_uri;
    iface->set_uri = multistreamer_http_src_uri_set_uri;
}

enum {
    MULTISTREAMER_HTTP_PROP_0,
    MULTISTREAMER_HTTP_PROP_URI
};

static int multistreamer_connect_http_stream(const char* uri) {
    if (!uri) return -1;
    if (strncmp(uri, "http://", 7) != 0) return -1;
    const char* p = uri + 7;
    const char* slash = strchr(p, '/');
    const char* path = slash ? slash : "/";
    for (const char* q = path; *q != '\0'; ++q) {
        unsigned char ch = (unsigned char)*q;
        if (ch < 0x20 || ch == 0x7f || ch == ' ') {
            return -1;
        }
    }
    char hostport[128] = {0};
    size_t hp_len = slash ? (size_t)(slash - p) : strlen(p);
    if (hp_len == 0 || hp_len >= sizeof(hostport)) return -1;
    memcpy(hostport, p, hp_len);

    char host[64] = {0};
    long port = 80;
    char* colon = strchr(hostport, ':');
    if (colon) {
        *colon = '\0';
        const char* port_str = colon + 1;
        if (port_str[0] == '\0') return -1;
        char* endptr = NULL;
        errno = 0;
        port = strtol(port_str, &endptr, 10);
        if (errno != 0 || !endptr || *endptr != '\0' || port <= 0 || port > 65535) {
            return -1;
        }
        snprintf(host, sizeof(host), "%s", hostport);
    } else {
        snprintf(host, sizeof(host), "%s", hostport);
    }
    if (strcmp(host, "localhost") == 0) {
        snprintf(host, sizeof(host), "127.0.0.1");
    } else if (strcmp(host, "127.0.0.1") != 0) {
        return -1;
    }

    int fd = socket(AF_INET, SOCK_STREAM, 0);
    if (fd < 0) return -1;

    struct timeval tv;
    tv.tv_sec = 30;
    tv.tv_usec = 0;
    setsockopt(fd, SOL_SOCKET, SO_RCVTIMEO, &tv, sizeof(tv));
    setsockopt(fd, SOL_SOCKET, SO_SNDTIMEO, &tv, sizeof(tv));

    struct sockaddr_in sin;
    memset(&sin, 0, sizeof(sin));
    sin.sin_family = AF_INET;
    sin.sin_port = htons((uint16_t)port);
    if (inet_pton(AF_INET, host, &sin.sin_addr) <= 0) {
        close(fd);
        return -1;
    }
    if (connect(fd, (struct sockaddr*)&sin, sizeof(sin)) < 0) {
        close(fd);
        return -1;
    }

    gchar* req = g_strdup_printf(
        "GET %s HTTP/1.0\r\nHost: 127.0.0.1:%ld\r\nUser-Agent: multistreamer/2.0\r\nConnection: close\r\n\r\n",
        path, port);
    if (!req) {
        close(fd);
        return -1;
    }
    size_t req_len = strlen(req);
    size_t total_sent = 0;
    while (total_sent < req_len) {
        ssize_t sent = send(fd, req + total_sent, req_len - total_sent, 0);
        if (sent <= 0) {
            g_free(req);
            close(fd);
            return -1;
        }
        total_sent += (size_t)sent;
    }
    g_free(req);

    char hdr[4096];
    size_t hlen = 0;
    while (hlen < sizeof(hdr) - 1) {
        ssize_t n = recv(fd, &hdr[hlen], 1, 0);
        if (n <= 0) {
            close(fd);
            return -1;
        }
        hlen++;
        if (hlen >= 4 && memcmp(&hdr[hlen - 4], "\r\n\r\n", 4) == 0) {
            hdr[hlen] = '\0';
            if ((strncmp(hdr, "HTTP/1.0 200", 12) != 0 && strncmp(hdr, "HTTP/1.1 200", 12) != 0) ||
                (hdr[12] != ' ' && hdr[12] != '\r')) {
                close(fd);
                return -1;
            }
            // Upstream HLS retries / stall detection run up to ~30s in Go, so
            // give fdsrc more headroom than that to avoid blind -5 timeouts
            // before StreamServer reports the underlying failure.
            struct timeval stream_tv;
            stream_tv.tv_sec = 45;
            stream_tv.tv_usec = 0;
            setsockopt(fd, SOL_SOCKET, SO_RCVTIMEO, &stream_tv, sizeof(stream_tv));
            return fd;
        }
    }
    close(fd);
    return -1;
}

static GstStateChangeReturn multistreamer_http_src_change_state(GstElement* element, GstStateChange transition) {
    MultiStreamerHttpSrc* self = (MultiStreamerHttpSrc*)element;
    if (!self->fdsrc) {
        return GST_STATE_CHANGE_FAILURE;
    }
    if (transition == GST_STATE_CHANGE_READY_TO_PAUSED) {
        if (self->sock_fd >= 0) {
            close(self->sock_fd);
            self->sock_fd = -1;
        }
        GST_OBJECT_LOCK(self);
        gchar* u = g_strdup(self->uri);
        GST_OBJECT_UNLOCK(self);

        int fd = multistreamer_connect_http_stream(u);
        g_free(u);
        if (fd < 0) {
            GST_ELEMENT_ERROR(self, RESOURCE, OPEN_READ, ("Failed to connect to local audio stream"), (NULL));
            return GST_STATE_CHANGE_FAILURE;
        }
        self->sock_fd = fd;
        g_object_set(G_OBJECT(self->fdsrc), "fd", fd, NULL);
    }

    GstStateChangeReturn ret = GST_ELEMENT_CLASS(multistreamer_http_src_parent_class)->change_state(element, transition);

    if ((transition == GST_STATE_CHANGE_READY_TO_PAUSED && ret == GST_STATE_CHANGE_FAILURE) ||
        transition == GST_STATE_CHANGE_PAUSED_TO_READY ||
        transition == GST_STATE_CHANGE_READY_TO_NULL) {
        if (self->sock_fd >= 0) {
            close(self->sock_fd);
            self->sock_fd = -1;
        }
    }
    return ret;
}

static void multistreamer_http_src_set_property(GObject* object, guint prop_id, const GValue* value, GParamSpec* pspec) {
    MultiStreamerHttpSrc* self = (MultiStreamerHttpSrc*)object;
    if (prop_id == MULTISTREAMER_HTTP_PROP_URI) {
        multistreamer_http_src_uri_set_uri((GstURIHandler*)self, g_value_get_string(value), NULL);
    } else {
        G_OBJECT_WARN_INVALID_PROPERTY_ID(object, prop_id, pspec);
    }
}

static void multistreamer_http_src_get_property(GObject* object, guint prop_id, GValue* value, GParamSpec* pspec) {
    MultiStreamerHttpSrc* self = (MultiStreamerHttpSrc*)object;
    if (prop_id == MULTISTREAMER_HTTP_PROP_URI) {
        g_value_take_string(value, multistreamer_http_src_uri_get_uri((GstURIHandler*)self));
    } else {
        G_OBJECT_WARN_INVALID_PROPERTY_ID(object, prop_id, pspec);
    }
}

static void multistreamer_http_src_finalize(GObject* object) {
    MultiStreamerHttpSrc* self = (MultiStreamerHttpSrc*)object;
    if (self->sock_fd >= 0) {
        close(self->sock_fd);
        self->sock_fd = -1;
    }
    g_free(self->uri);
    G_OBJECT_CLASS(multistreamer_http_src_parent_class)->finalize(object);
}

static void multistreamer_http_src_class_init(MultiStreamerHttpSrcClass* klass) {
    GObjectClass* gobject_class = G_OBJECT_CLASS(klass);
    GstElementClass* element_class = GST_ELEMENT_CLASS(klass);
    gobject_class->set_property = multistreamer_http_src_set_property;
    gobject_class->get_property = multistreamer_http_src_get_property;
    gobject_class->finalize = multistreamer_http_src_finalize;
    element_class->change_state = multistreamer_http_src_change_state;
    g_object_class_install_property(gobject_class, MULTISTREAMER_HTTP_PROP_URI,
        g_param_spec_string("uri", "URI", "URI", NULL, G_PARAM_READWRITE | G_PARAM_STATIC_STRINGS));
    gst_element_class_add_static_pad_template(element_class, &multistreamer_http_src_tmpl);
    gst_element_class_set_static_metadata(element_class,
        "MultiStreamer Loopback HTTP Source", "Source/Network",
        "Embedded HTTP client source", "multistreamer");
}

static void multistreamer_http_src_init(MultiStreamerHttpSrc* self) {
    self->sock_fd = -1;
    self->fdsrc = gst_element_factory_make("fdsrc", "inner-fdsrc");
    if (!self->fdsrc) return;
    gst_bin_add(GST_BIN(self), self->fdsrc);
    GstPad* target = gst_element_get_static_pad(self->fdsrc, "src");
    if (target) {
        GstPad* ghost = gst_ghost_pad_new("src", target);
        if (ghost) {
            gst_element_add_pad(GST_ELEMENT(self), ghost);
        }
        gst_object_unref(target);
    }
}
#endif

// AAC encoder delay: iTunes-encoded AAC starts with 2112 priming samples
// that ADTS has no field to describe, so the decoder plays them and every
// gapless join carries ~48 ms of near-silence. HE-AAC decoders add SBR delay
// on top; that part varies by decoder and is left alone.
#define MULTISTREAMER_AAC_PRIMING 2112

// A start_seg stream begins mid-track (a seek), past the priming. Only the
// .aac streams carry AAC priming; library uploads are served as .mp3 or .m4a.
static gboolean multistreamer_uri_is_whole_track(const gchar* uri) {
    return uri && strstr(uri, ".aac") && !strstr(uri, "start_seg=");
}

// on_filter_event moves each whole-track stream's segment start past the
// priming, so the sink drops those samples. Runs on the streaming thread.
static GstPadProbeReturn on_filter_event(GstPad* pad, GstPadProbeInfo* info, gpointer user_data) {
    MultiStreamerGstState* st = (MultiStreamerGstState*)user_data;
    GstEvent* ev = GST_PAD_PROBE_INFO_EVENT(info);
    if (GST_EVENT_TYPE(ev) == GST_EVENT_STREAM_START) {
        g_mutex_lock(&st->mu);
        st->trim_cur = st->trim_next;
        st->trim_next = FALSE;
        g_mutex_unlock(&st->mu);
        return GST_PAD_PROBE_OK;
    }
    if (GST_EVENT_TYPE(ev) != GST_EVENT_SEGMENT)
        return GST_PAD_PROBE_OK;

    const GstSegment* seg = NULL;
    gst_event_parse_segment(ev, &seg);
    // A base of zero is a fresh start (new URI or flush), even for a stream
    // that is not trimmed, such as a seek's start_seg stream.
    g_mutex_lock(&st->mu);
    if (seg->base == 0) st->trimmed = 0;
    gboolean should_trim = st->trim_cur;
    if (!should_trim) {
        g_mutex_unlock(&st->mu);
        return GST_PAD_PROBE_OK;
    }
    gint rate = 0;
    GstCaps* caps = gst_pad_get_current_caps(pad);
    if (caps) {
        if (gst_caps_get_size(caps) > 0) {
            GstStructure* s = gst_caps_get_structure(caps, 0);
            if (s) {
                gst_structure_get_int(s, "rate", &rate);
            }
        }
        gst_caps_unref(caps);
    }
    if (seg->format != GST_FORMAT_TIME || rate <= 0) {
        g_mutex_unlock(&st->mu);
        return GST_PAD_PROBE_OK;
    }
    st->trim_cur = FALSE;

    GstSegment s2;
    gst_segment_copy_into(seg, &s2);
    guint64 delay = gst_util_uint64_scale_int(MULTISTREAMER_AAC_PRIMING, GST_SECOND, rate);
    // Upstream places each gapless stream at the untrimmed end of the
    // previous one, so pull it back by everything cut so far.
    s2.base -= MIN(s2.base, st->trimmed);
    st->trimmed += delay;
    g_mutex_unlock(&st->mu);
    s2.start += delay;
    if (s2.position < s2.start) s2.position = s2.start;
    GstEvent* nev = gst_event_new_segment(&s2);
    gst_event_set_seqnum(nev, gst_event_get_seqnum(ev));
    gst_event_unref(ev);
    GST_PAD_PROBE_INFO_DATA(info) = nev;
    return GST_PAD_PROBE_OK;
}

// ── ReplayGain ──────────────────────────────────────────────────────────────

// multistreamer_rg_factor returns the linear gain for the current stream. The caller
// holds st->mu. Tags win over a measured gain. Streams with neither and mode off give exactly 1.0, which makes the
// volume element pass samples through untouched. The result never pushes the
// tagged peak past full scale; with no peak tag, positive gain is not applied.
static gdouble multistreamer_rg_factor(const MultiStreamerGstState* st) {
    if (st->rg_mode == MULTISTREAMER_RG_OFF) return 1.0;
    int g = MULTISTREAMER_RG_TAG_TG;
    if ((st->rg_mode == MULTISTREAMER_RG_ALBUM && st->rg_has[MULTISTREAMER_RG_TAG_AG]) || !st->rg_has[g])
        g = MULTISTREAMER_RG_TAG_AG;
    gdouble gain, peak = 1.0;
    if (st->rg_has[g]) {
        gain = st->rg_val[g];
    } else if (st->loud_has) {
        gain = st->loud_val[0];
        if (st->loud_val[1] > 0.0) peak = st->loud_val[1];
        g = -1;
    } else {
        return 1.0;
    }
    if (!isfinite(gain)) return 1.0;
    gdouble lin = pow(10.0, CLAMP(gain, -51.0, 51.0) / 20.0);
    if (g >= 0 && st->rg_has[g + 1] && isfinite(st->rg_val[g + 1]) && st->rg_val[g + 1] > 0.0)
        peak = st->rg_val[g + 1];
    return MIN(lin, 1.0 / peak);
}

// multistreamer_rg_apply pushes the current factor to the volume element. Called on the
// streaming thread, it takes effect on the next buffer of that stream.
static void multistreamer_rg_apply(MultiStreamerGstState* st) {
    g_mutex_lock(&st->mu);
    gdouble f = multistreamer_rg_factor(st);
    g_mutex_unlock(&st->mu);
    if (st->rg_volume) g_object_set(G_OBJECT(st->rg_volume), "volume", f, NULL);
}

static GstPadProbeReturn on_rg_event(GstPad* pad, GstPadProbeInfo* info, gpointer user_data) {
    (void)pad;
    static const char* const names[4] = {
        GST_TAG_TRACK_GAIN, GST_TAG_TRACK_PEAK, GST_TAG_ALBUM_GAIN, GST_TAG_ALBUM_PEAK
    };
    MultiStreamerGstState* st = (MultiStreamerGstState*)user_data;
    GstEvent* ev = GST_PAD_PROBE_INFO_EVENT(info);
    if (GST_EVENT_TYPE(ev) == GST_EVENT_STREAM_START) {
        g_mutex_lock(&st->mu);
        memset(st->rg_has, 0, sizeof(st->rg_has));
        st->loud_has = st->loud_next_has;
        memcpy(st->loud_val, st->loud_next_val, sizeof(st->loud_val));
        st->fade_in = st->fade_in_next;
        st->fade_in_next = 0;
        st->out_from = st->out_to = 0;
        g_mutex_unlock(&st->mu);
        multistreamer_rg_apply(st);
    } else if (GST_EVENT_TYPE(ev) == GST_EVENT_TAG) {
        GstTagList* tags = NULL;
        gst_event_parse_tag(ev, &tags);
        if (!tags) return GST_PAD_PROBE_OK;
        g_mutex_lock(&st->mu);
        for (int i = 0; i < 4; i++) {
            gdouble v;
            if (gst_tag_list_get_double(tags, names[i], &v)) {
                st->rg_has[i] = TRUE;
                st->rg_val[i] = v;
            }
        }
        g_mutex_unlock(&st->mu);
        multistreamer_rg_apply(st);
    }
    return GST_PAD_PROBE_OK;
}

// multistreamer_loud_stage looks up the measured gain for the stream about to load. The
// caller holds st->mu.
static void multistreamer_loud_stage(MultiStreamerGstState* st, const gchar* uri) {
    const gdouble* v = st->loud && uri ? g_hash_table_lookup(st->loud, uri) : NULL;
    st->loud_next_has = v != NULL;
    if (v) memcpy(st->loud_next_val, v, sizeof(st->loud_next_val));
}

static void multistreamer_loud_set(MultiStreamerGstState* st, const char* uri, gdouble gain, gdouble peak) {
    gdouble* v = g_new(gdouble, 2);
    v[0] = gain;
    v[1] = peak;
    g_mutex_lock(&st->mu);
    if (!st->loud) st->loud = g_hash_table_new_full(g_str_hash, g_str_equal, g_free, g_free);
    g_hash_table_replace(st->loud, g_strdup(uri), v);
    g_mutex_unlock(&st->mu);
}

// multistreamer_apply_format has gain and fades run in 32-bit float, which holds 16- and
// 24-bit samples exactly. With both off the format is left alone.
static void multistreamer_apply_format(MultiStreamerGstState* st) {
    if (!st->rg_format) return;
    g_mutex_lock(&st->mu);
    gboolean flt = st->rg_mode != MULTISTREAMER_RG_OFF || st->want_float;
    g_mutex_unlock(&st->mu);
    GstCaps* caps = !flt ? gst_caps_new_any()
        : gst_caps_new_simple("audio/x-raw", "format", G_TYPE_STRING, "F32LE", NULL);
    g_object_set(G_OBJECT(st->rg_format), "caps", caps, NULL);
    gst_caps_unref(caps);
}

// multistreamer_gst_set_replaygain switches mode live.
static void multistreamer_gst_set_replaygain(MultiStreamerGstState* st, gint mode) {
    if (!st || !st->rg_volume || !st->rg_format) return;
    g_mutex_lock(&st->mu);
    st->rg_mode = mode;
    g_mutex_unlock(&st->mu);
    multistreamer_apply_format(st);
    multistreamer_rg_apply(st);
}

// ── Crossfade ───────────────────────────────────────────────────────────────

static void multistreamer_set_float(MultiStreamerGstState* st, gboolean on) {
    g_mutex_lock(&st->mu);
    gboolean changed = st->want_float != on;
    st->want_float = on;
    g_mutex_unlock(&st->mu);
    if (changed) multistreamer_apply_format(st);
}

static void multistreamer_set_fade_out(MultiStreamerGstState* st, guint64 from, guint64 to) {
    g_mutex_lock(&st->mu);
    st->out_from = from;
    st->out_to = to;
    g_mutex_unlock(&st->mu);
}

// on_fade_buffer applies the fades. Both are straight lines, so two tracks fading
// against each other never add up to more than full scale.
static GstPadProbeReturn on_fade_buffer(GstPad* pad, GstPadProbeInfo* info, gpointer user_data) {
    MultiStreamerGstState* st = (MultiStreamerGstState*)user_data;
    GstBuffer* buf = GST_PAD_PROBE_INFO_BUFFER(info);
    g_mutex_lock(&st->mu);
    GstClockTime in = st->fade_in, from = st->out_from, to = st->out_to;
    g_mutex_unlock(&st->mu);
    if (!buf || (in == 0 && to <= from) || !GST_BUFFER_PTS_IS_VALID(buf)) return GST_PAD_PROBE_OK;

    GstClockTime t = GST_CLOCK_TIME_NONE;
    GstEvent* ev = gst_pad_get_sticky_event(pad, GST_EVENT_SEGMENT, 0);
    if (ev) {
        const GstSegment* seg = NULL;
        gst_event_parse_segment(ev, &seg);
        if (seg->format == GST_FORMAT_TIME)
            t = gst_segment_to_stream_time(seg, GST_FORMAT_TIME, GST_BUFFER_PTS(buf));
        gst_event_unref(ev);
    }
    if (!GST_CLOCK_TIME_IS_VALID(t)) return GST_PAD_PROBE_OK;
    gint rate = 0, ch = 0;
    gboolean flt = FALSE;
    GstCaps* caps = gst_pad_get_current_caps(pad);
    if (caps) {
        GstStructure* s = gst_caps_get_structure(caps, 0);
        flt = g_strcmp0(gst_structure_get_string(s, "format"), "F32LE") == 0;
        gst_structure_get_int(s, "rate", &rate);
        gst_structure_get_int(s, "channels", &ch);
        gst_caps_unref(caps);
    }
    if (!flt || rate <= 0 || ch <= 0) return GST_PAD_PROBE_OK;
    gsize frames = gst_buffer_get_size(buf) / (sizeof(gfloat) * (gsize)ch);
    GstClockTime end = t + gst_util_uint64_scale_int(frames, GST_SECOND, rate);
    if (t >= in && (to <= from || end <= from)) return GST_PAD_PROBE_OK;

    buf = gst_buffer_make_writable(buf);
    GST_PAD_PROBE_INFO_DATA(info) = buf;
    GstMapInfo map;
    if (!gst_buffer_map(buf, &map, GST_MAP_READWRITE)) return GST_PAD_PROBE_OK;
    gfloat* x = (gfloat*)map.data;
    for (gsize i = 0; i < frames; i++) {
        gdouble at = (gdouble)t + (gdouble)i * 1e9 / rate, g = 1.0;
        if (in > 0) g = MIN(g, at / (gdouble)in);
        if (to > from) g = MIN(g, ((gdouble)to - at) / (gdouble)(to - from));
        g = CLAMP(g, 0.0, 1.0);
        for (gint c = 0; c < ch; c++) x[i * (gsize)ch + (gsize)c] *= (gfloat)g;
    }
    gst_buffer_unmap(buf, &map);
    return GST_PAD_PROBE_OK;
}

// ── Visualizer tap ──────────────────────────────────────────────────────────

#define MULTISTREAMER_TAP_SIZE (1u << 18) // over a second at 192 kHz; a power of two

// on_tap_buffer copies samples for the visualizer. It never changes the buffer
// and does nothing while the visualizer is off.
static GstPadProbeReturn on_tap_buffer(GstPad* pad, GstPadProbeInfo* info, gpointer user_data) {
    MultiStreamerGstState* st = (MultiStreamerGstState*)user_data;
    g_mutex_lock(&st->mu);
    gboolean on = st->tap != NULL;
    g_mutex_unlock(&st->mu);
    GstBuffer* buf = GST_PAD_PROBE_INFO_BUFFER(info);
    if (!on || !buf || !GST_BUFFER_PTS_IS_VALID(buf)) return GST_PAD_PROBE_OK;

    gint rate = 0, ch = 0;
    int fmt = 0; // 1: S16, 2: F32, 3: F64
    GstCaps* caps = gst_pad_get_current_caps(pad);
    if (caps) {
        GstStructure* s = gst_caps_get_structure(caps, 0);
        const gchar* f = gst_structure_get_string(s, "format");
        gst_structure_get_int(s, "rate", &rate);
        gst_structure_get_int(s, "channels", &ch);
        if (g_strcmp0(f, "S16LE") == 0) fmt = 1;
        else if (g_strcmp0(f, "F32LE") == 0) fmt = 2;
        else if (g_strcmp0(f, "F64LE") == 0) fmt = 3;
        gst_caps_unref(caps);
    }
    GstClockTime start = GST_CLOCK_TIME_NONE;
    GstEvent* ev = gst_pad_get_sticky_event(pad, GST_EVENT_SEGMENT, 0);
    if (ev) {
        const GstSegment* seg = NULL;
        gst_event_parse_segment(ev, &seg);
        if (seg->format == GST_FORMAT_TIME)
            start = gst_segment_to_running_time(seg, GST_FORMAT_TIME, GST_BUFFER_PTS(buf));
        gst_event_unref(ev);
    }
    GstMapInfo map;
    if (!fmt || rate <= 0 || ch <= 0 || !GST_CLOCK_TIME_IS_VALID(start) || !gst_buffer_map(buf, &map, GST_MAP_READ))
        return GST_PAD_PROBE_OK;
    gsize width = fmt == 1 ? 2 : fmt == 2 ? 4 : 8;
    gsize frames = map.size / (width * (gsize)ch);
    g_mutex_lock(&st->mu);
    if (st->tap) {
        if (st->tap_rate != rate) {
            st->tap_rate = rate;
            st->tap_n = 0;
        }
        for (gsize i = 0; i < frames; i++) {
            gdouble sum = 0;
            for (gint c = 0; c < ch; c++) {
                gsize k = i * (gsize)ch + (gsize)c;
                sum += fmt == 1 ? ((const gint16*)map.data)[k] / 32768.0
                     : fmt == 2 ? (gdouble)((const gfloat*)map.data)[k]
                                : ((const gdouble*)map.data)[k];
            }
            st->tap[(st->tap_n + i) & (MULTISTREAMER_TAP_SIZE - 1)] = (gfloat)(sum / ch);
        }
        st->tap_n += frames;
        st->tap_end = start + gst_util_uint64_scale_int(frames, GST_SECOND, rate);
    }
    g_mutex_unlock(&st->mu);
    gst_buffer_unmap(buf, &map);
    return GST_PAD_PROBE_OK;
}

static void multistreamer_tap_enable(MultiStreamerGstState* st, gboolean on) {
    gfloat* fresh = on ? g_new0(gfloat, MULTISTREAMER_TAP_SIZE) : NULL;
    g_mutex_lock(&st->mu);
    if (!on || !st->tap) {
        gfloat* old = st->tap;
        st->tap = fresh;
        fresh = old;
        st->tap_n = 0;
        st->tap_rate = 0;
    }
    g_mutex_unlock(&st->mu);
    g_free(fresh);
}

static gint multistreamer_tap_rate(MultiStreamerGstState* st) {
    g_mutex_lock(&st->mu);
    gint r = st->tap ? st->tap_rate : 0;
    g_mutex_unlock(&st->mu);
    return r;
}

// multistreamer_tap_read copies the n samples around the moment now being heard. The tap
// sits ahead of the output buffers, so the newest samples are still to come.
// It fails when that moment is not in the tap, such as just after a seek.
static gboolean multistreamer_tap_read(GstElement* p, MultiStreamerGstState* st, gint rate, gfloat* out, guint n) {
    GstClock* clock = gst_element_get_clock(p);
    if (!clock) return FALSE;
    GstClockTime t = gst_clock_get_time(clock), base = gst_element_get_base_time(p);
    gst_object_unref(clock);
    if (!GST_CLOCK_TIME_IS_VALID(t) || t < base) return FALSE;
    t -= base;
    gboolean ok = FALSE;
    g_mutex_lock(&st->mu);
    if (st->tap && st->tap_rate == rate && st->tap_n >= n) {
        guint64 ahead = st->tap_end > t ? gst_util_uint64_scale_int(st->tap_end - t, rate, GST_SECOND) : 0;
        ahead = ahead > n / 2 ? ahead - n / 2 : 0;
        gboolean stale = st->tap_end + GST_SECOND / 2 < t;
        if (!stale && ahead + n <= MIN(st->tap_n, MULTISTREAMER_TAP_SIZE)) {
            guint64 from = st->tap_n - ahead - n;
            for (guint i = 0; i < n; i++) out[i] = st->tap[(from + i) & (MULTISTREAMER_TAP_SIZE - 1)];
            ok = TRUE;
        }
    }
    g_mutex_unlock(&st->mu);
    return ok;
}

// multistreamer_rg_wrap_filter returns a bin of "format ! volume ! inner", or inner
// itself when the elements (coreelements, gst-plugins-base) are missing.
static GstElement* multistreamer_rg_wrap_filter(GstElement* inner, MultiStreamerGstState* st) {
    GstElement* fmt = gst_element_factory_make("capsfilter", "multistreamer-rg-format");
    GstElement* vol = gst_element_factory_make("volume", "multistreamer-rg-volume");
    if (!fmt || !vol) {
        if (fmt) gst_object_unref(fmt);
        if (vol) gst_object_unref(vol);
        return inner;
    }
    GstElement* bin = gst_bin_new("multistreamer-filter-bin");
    gst_bin_add_many(GST_BIN(bin), fmt, vol, inner, NULL);
    gst_element_link_many(fmt, vol, inner, NULL);
    GstPad* sink = gst_element_get_static_pad(fmt, "sink");
    GstPad* src = gst_element_get_static_pad(inner, "src");
    gst_element_add_pad(bin, gst_ghost_pad_new("sink", sink));
    gst_element_add_pad(bin, gst_ghost_pad_new("src", src));
    gst_object_unref(sink);
    gst_object_unref(src);
    GstPad* vp = gst_element_get_static_pad(vol, "sink");
    gst_pad_add_probe(vp, GST_PAD_PROBE_TYPE_EVENT_DOWNSTREAM, on_rg_event, st, NULL);
    gst_object_unref(vp);
    vp = gst_element_get_static_pad(vol, "src");
    gst_pad_add_probe(vp, GST_PAD_PROBE_TYPE_BUFFER, on_fade_buffer, st, NULL);
    gst_object_unref(vp);
    st->rg_format = fmt;
    st->rg_volume = vol;
    return bin;
}

static void on_about_to_finish(GstElement* playbin, gpointer user_data) {
    MultiStreamerGstState* st = (MultiStreamerGstState*)user_data;
    if (!st) return;
    gchar* uri = NULL;
    g_mutex_lock(&st->mu);
    if (st->next_uri && st->next_uri[0] != '\0') {
        uri = st->next_uri;
        st->next_uri = NULL;
    }
    if (uri) {
        st->trim_next = multistreamer_uri_is_whole_track(uri);
        multistreamer_loud_stage(st, uri);
    }
    g_mutex_unlock(&st->mu);
    if (!uri) return;

    g_object_set(G_OBJECT(playbin), "uri", uri, NULL);
    GstStructure* s = gst_structure_new("multistreamer-about-to-finish",
        "uri", G_TYPE_STRING, uri, NULL);
    gst_element_post_message(playbin, gst_message_new_application(GST_OBJECT(playbin), s));
    g_free(uri);
}

static MultiStreamerGstState* multistreamer_gst_state_new(void) {
    MultiStreamerGstState* st = g_new0(MultiStreamerGstState, 1);
    g_mutex_init(&st->mu);
    return st;
}

static void multistreamer_gst_state_set_next_uri(MultiStreamerGstState* st, const char* uri) {
    if (!st) return;
    g_mutex_lock(&st->mu);
    g_free(st->next_uri);
    st->next_uri = (uri && uri[0] != '\0') ? g_strdup(uri) : NULL;
    g_mutex_unlock(&st->mu);
}

static void multistreamer_gst_state_free(MultiStreamerGstState* st) {
    if (!st) return;
    g_mutex_lock(&st->mu);
    g_free(st->next_uri);
    st->next_uri = NULL;
    g_free(st->tap);
    st->tap = NULL;
    if (st->loud) g_hash_table_destroy(st->loud);
    st->loud = NULL;
    g_mutex_unlock(&st->mu);
    g_mutex_clear(&st->mu);
    g_free(st);
}
static int multistreamer_gst_has_element(const char* name) {
    GstElementFactory* f = gst_element_factory_find(name);
    if (f) {
        gst_object_unref(f);
        return 1;
    }
    return 0;
}

static void multistreamer_gst_set_element_rank(const char* name, int rank) {
    GstElementFactory* f = gst_element_factory_find(name);
    if (f) {
        gst_plugin_feature_set_rank(GST_PLUGIN_FEATURE(f), (guint)rank);
        gst_object_unref(f);
    }
}

static int multistreamer_gst_get_element_rank(const char* name) {
    GstElementFactory* f = gst_element_factory_find(name);
    if (!f) return -1;
    guint r = gst_plugin_feature_get_rank(GST_PLUGIN_FEATURE(f));
    gst_object_unref(f);
    return (int)r;
}

static void multistreamer_gst_init(void) {
    if (!gst_is_initialized())
        gst_init(NULL, NULL);
    // multistreameraacparse outranks aacparse (PRIMARY + 1). aacparse stays in
    // lost-sync mode after a stream starts and drops a whole frame whenever a
    // read ends a few bytes into the next ADTS header, which loses several
    // 23 ms frames at the start of every track. Our stream always comes from
    // our own server as clean ADTS, which multistreameraacparse frames exactly.
    gst_element_register(NULL, "multistreameraacparse", GST_RANK_PRIMARY + 2, multistreamer_aac_parse_get_type());
    // Prefer multistreamerhttpsrc over souphttpsrc for local loopback streams so GStreamer
    // does not dlopen libgstsoup/libsoup/libgnutls/libsqlite3 on the loopback path.
#ifndef G_OS_WIN32
    gst_element_register(NULL, "multistreamerhttpsrc", GST_RANK_PRIMARY + 1, multistreamer_http_src_get_type());
#endif
    // Disable remote HTTP sources and adaptive playlist demuxers so GStreamer
    // can never issue outbound network requests or parse nested remote manifests.
    const char* disabled[] = {"hlsdemux", "dashdemux", "mssdemux", "souphttpsrc", "curlhttpsrc", "neonhttpsrc", NULL};
    for (int i = 0; disabled[i] != NULL; i++) {
        multistreamer_gst_set_element_rank(disabled[i], GST_RANK_NONE);
    }
}

static int multistreamer_gst_has_aac_decoder(void) {
    const char* candidates[] = {"avdec_aac", "faad", "fdkaacdec", NULL};
    for (int i = 0; candidates[i] != NULL; i++) {
        if (multistreamer_gst_has_element(candidates[i])) {
            return 1;
        }
    }
    return 0;
}

// on_filter_buffer applies the built-in 10-band biquad equalizer when
// gstreamer1.0-plugins-good's equalizer-10bands is not installed.
static GstPadProbeReturn on_filter_buffer(GstPad* pad, GstPadProbeInfo* info, gpointer user_data) {
    MultiStreamerGstState* st = (MultiStreamerGstState*)user_data;
    GstBuffer* buf = GST_PAD_PROBE_INFO_BUFFER(info);
    if (!buf) return GST_PAD_PROBE_OK;

    gint rate = 0, channels = 0;
    gboolean is_s16 = FALSE, is_f32 = FALSE;
    GstCaps* caps = gst_pad_get_current_caps(pad);
    if (caps) {
        if (gst_caps_get_size(caps) > 0) {
            GstStructure* s = gst_caps_get_structure(caps, 0);
            if (s) {
                gst_structure_get_int(s, "rate", &rate);
                gst_structure_get_int(s, "channels", &channels);
                const gchar* fmt = gst_structure_get_string(s, "format");
                if (fmt) {
                    if (strcmp(fmt, "S16LE") == 0) is_s16 = TRUE;
                    else if (strcmp(fmt, "F32LE") == 0) is_f32 = TRUE;
                }
            }
        }
        gst_caps_unref(caps);
    }
    if (rate <= 0 || channels <= 0 || channels > 2 || (!is_s16 && !is_f32))
        return GST_PAD_PROBE_OK;

    g_mutex_lock(&st->mu);
    if (st->eq_ver != st->eq_seen || st->eq_rate != rate) {
        for (int b = 0; b < MULTISTREAMER_EQ_BANDS; b++) {
            multistreamer_biquad_design(&st->eq_bank[b], (double)rate, multistreamer_eq_freqs[b], st->eq_gains[b]);
        }
        st->eq_seen = st->eq_ver;
        st->eq_rate = rate;
    }
    gboolean any_active = FALSE;
    for (int b = 0; b < MULTISTREAMER_EQ_BANDS; b++) {
        if (st->eq_bank[b].active) {
            any_active = TRUE;
            break;
        }
    }
    if (!any_active) {
        g_mutex_unlock(&st->mu);
        return GST_PAD_PROBE_OK;
    }

    buf = gst_buffer_make_writable(buf);
    GST_PAD_PROBE_INFO_DATA(info) = buf;
    GstMapInfo map;
    if (gst_buffer_map(buf, &map, GST_MAP_READWRITE)) {
        if (is_s16) {
            gint16* samples = (gint16*)map.data;
            size_t frames = map.size / (sizeof(gint16) * (size_t)channels);
            for (size_t f = 0; f < frames; f++) {
                for (int c = 0; c < channels; c++) {
                    double x = (double)samples[f * (size_t)channels + (size_t)c];
                    for (int b = 0; b < MULTISTREAMER_EQ_BANDS; b++) {
                        if (st->eq_bank[b].active) x = multistreamer_biquad_run(&st->eq_bank[b], x, c);
                    }
                    if (!isfinite(x)) x = 0.0;
                    if (x > 32767.0) x = 32767.0;
                    if (x < -32768.0) x = -32768.0;
                    samples[f * (size_t)channels + (size_t)c] = (gint16)x;
                }
            }
        } else if (is_f32) {
            gfloat* samples = (gfloat*)map.data;
            size_t frames = map.size / (sizeof(gfloat) * (size_t)channels);
            for (size_t f = 0; f < frames; f++) {
                for (int c = 0; c < channels; c++) {
                    double x = (double)samples[f * (size_t)channels + (size_t)c];
                    if (!isfinite(x)) x = 0.0;
                    for (int b = 0; b < MULTISTREAMER_EQ_BANDS; b++) {
                        if (st->eq_bank[b].active) x = multistreamer_biquad_run(&st->eq_bank[b], x, c);
                    }
                    if (!isfinite(x)) x = 0.0;
                    if (x > 1.0) x = 1.0;
                    if (x < -1.0) x = -1.0;
                    samples[f * (size_t)channels + (size_t)c] = (gfloat)x;
                }
            }
        }
        gst_buffer_unmap(buf, &map);
    }
    g_mutex_unlock(&st->mu);
    return GST_PAD_PROBE_OK;
}

// on_avdemux_aiff_no_more_pads handles GStreamer's demuxer removal race when
// avdemux_aiff rejects an unsupported (24/32-bit) AIFF stream: avdemux_aiff
// emits no-more-pads with 0 source pads and races its task thread's EOS error
// against decodebin/parsebin teardown, which can silently discard the error.
// Posting the error on the top-level playbin guarantees the pipeline bus
// receives it deterministically.
static void on_avdemux_aiff_no_more_pads(GstElement* elem, gpointer user_data) {
    GstElement* playbin = (GstElement*)user_data;
    if (!elem || !playbin) return;
    GST_OBJECT_LOCK(elem);
    guint16 nsrc = elem->numsrcpads;
    GST_OBJECT_UNLOCK(elem);
    if (nsrc == 0) {
        GError* err = g_error_new_literal(GST_STREAM_ERROR, GST_STREAM_ERROR_DEMUX,
            "Internal data stream error.");
        GstMessage* msg = gst_message_new_error(GST_OBJECT(playbin), err,
            "avdemux_aiff: no supported audio stream");
        gst_element_post_message(playbin, msg);
        g_error_free(err);
    }
}

// on_source_setup keeps souphttpsrc on the loopback address it was given: no
// redirects, and no proxy from the environment.
static void on_source_setup(GstElement* playbin, GstElement* src, gpointer user_data) {
    (void)playbin;
    (void)user_data;
    GObjectClass* k = G_OBJECT_GET_CLASS(src);
    if (g_object_class_find_property(k, "automatic-redirect"))
        g_object_set(G_OBJECT(src), "automatic-redirect", FALSE, NULL);
    if (g_object_class_find_property(k, "proxy"))
        g_object_set(G_OBJECT(src), "proxy", "", NULL);
    // A relay may need a while to fetch the start of a song.
    if (g_object_class_find_property(k, "timeout"))
        g_object_set(G_OBJECT(src), "timeout", (guint)60, NULL);
}

static void on_deep_element_added(GstBin* bin, GstBin* sub_bin, GstElement* elem, gpointer user_data) {
    (void)sub_bin;
    (void)user_data;
    if (!elem || !bin) return;
    gchar* name = gst_element_get_name(elem);
    if (name) {
        if (g_str_has_prefix(name, "avdemux_aiff")) {
            g_signal_connect(elem, "no-more-pads",
                G_CALLBACK(on_avdemux_aiff_no_more_pads), (gpointer)bin);
        }
        g_free(name);
    }
}

#ifdef G_OS_WIN32
// multistreamer_gst_windows_output builds the WASAPI output. WASAPI has no volume control for
// a device opened exclusively, which would play at full level, so a volume element of our
// own always comes first. At 100% it passes samples through unchanged.
static GstElement* multistreamer_gst_windows_output(const char* device) {
    GstElement* bin = gst_parse_bin_from_description(
        "volume name=multistreamer-out-volume ! wasapi2sink name=multistreamer-out", TRUE, NULL);
    if (!bin || !device) return bin;
    GstElement* sink = gst_bin_get_by_name(GST_BIN(bin), "multistreamer-out");
    g_object_set(G_OBJECT(sink), "device", device, "exclusive", TRUE, NULL);
    gst_object_unref(sink);
    return bin;
}

// multistreamer_gst_out_element returns a named part of the current output, or NULL.
static GstElement* multistreamer_gst_out_element(GstElement* p, const char* name) {
    GstElement* out = NULL;
    GstElement* found = NULL;
    g_object_get(G_OBJECT(p), "audio-sink", &out, NULL);
    if (out) {
        if (GST_IS_BIN(out)) found = gst_bin_get_by_name(GST_BIN(out), name);
        gst_object_unref(out);
    }
    return found;
}
#endif

// multistreamer_gst_default_output sets up the system's normal output.
static void multistreamer_gst_default_output(GstElement* p) {
#ifdef G_OS_WIN32
    g_object_set(G_OBJECT(p), "audio-sink", multistreamer_gst_windows_output(NULL), NULL);
#else
    if (multistreamer_gst_has_element("autoaudiosink")) {
        g_object_set(G_OBJECT(p), "audio-sink", NULL, NULL);
        return;
    }
    // autoaudiosink ships in gst-plugins-good (libgstautodetect). When
    // it is absent, explicitly select pipewiresink, pulsesink, or
    // alsasink (which ships in gst-plugins-base).
    const char* sinks[] = {"pipewiresink", "pulsesink", "alsasink", NULL};
    for (int i = 0; sinks[i] != NULL; i++) {
        GstElement* sink = gst_element_factory_make(sinks[i], "multistreamer-sink");
        if (sink) {
            g_object_set(G_OBJECT(p), "audio-sink", sink, NULL);
            break;
        }
    }
#endif
}

// multistreamer_gst_new creates a playbin pipeline (falling back to playbin3), and
// attaches a 10-band equalizer audio-filter when gstreamer1.0-plugins-good is
// installed (an identity filter with embedded biquad DSP otherwise, to carry
// both the priming trim and the 10-band EQ). playbin is preferred over playbin3
// because GStreamer's uridecodebin3/decodebin3 can stall READY->PAUSED and miss
// gapless about-to-finish transitions under single-core contention.
//
// sinkDesc, when set, is a gst-launch bin description that replaces the audio
// output. Tests use it to capture the samples that would reach the device.
static GstElement* multistreamer_gst_new(GstElement** eqOut, MultiStreamerGstState* st, const char* sinkDesc) {
    GstElement* p = gst_element_factory_make("playbin", "multistreamer-audio");
    if (!p) p = gst_element_factory_make("playbin3", "multistreamer-audio");
    if (p) {
        // Audio-only playback flags (GST_PLAY_FLAG_AUDIO | GST_PLAY_FLAG_SOFT_VOLUME)
        // skip video/subtitle/vis/deinterlace bins even when files embed cover art.
        GObjectClass* klass = G_OBJECT_GET_CLASS(p);
        if (g_object_class_find_property(klass, "flags") != NULL) {
            g_object_set(G_OBJECT(p), "flags", (guint)(0x02 | 0x10), NULL);
        }
        if (g_object_class_find_property(klass, "buffer-size") != NULL) {
            g_object_set(G_OBJECT(p), "buffer-size", (gint)(256 * 1024), NULL);
        }
        g_signal_connect(p, "about-to-finish", G_CALLBACK(on_about_to_finish), (gpointer)st);
        g_signal_connect(p, "source-setup", G_CALLBACK(on_source_setup), NULL);
        g_signal_connect(p, "deep-element-added", G_CALLBACK(on_deep_element_added), NULL);
        const char* null_env = getenv("MULTISTREAMER_NULL_AUDIO");
        if (sinkDesc && sinkDesc[0] != '\0') {
            GstElement* sink = gst_parse_bin_from_description(sinkDesc, TRUE, NULL);
            if (sink) g_object_set(G_OBJECT(p), "audio-sink", sink, NULL);
        } else if (null_env && strcmp(null_env, "1") == 0) {
            GstElement* fake = gst_element_factory_make("fakesink", "multistreamer-nullsink");
            if (fake) {
                g_object_set(G_OBJECT(fake), "sync", (gboolean)TRUE, NULL);
                g_object_set(G_OBJECT(p), "audio-sink", fake, NULL);
            }
        } else {
            multistreamer_gst_default_output(p);
        }
        GstElement* filter = NULL;
        if (eqOut) {
            filter = gst_element_factory_make("equalizer-10bands", "multistreamer-eq");
            *eqOut = filter;
        }
        // When equalizer-10bands is unavailable, identity carries both the
        // priming trim event probe and the embedded 10-band biquad buffer probe.
        gboolean use_embedded_eq = (filter == NULL);
        if (!filter) filter = gst_element_factory_make("identity", "multistreamer-filter");
        if (filter) {
            GstPad* tap = gst_element_get_static_pad(filter, "src");
            if (tap) {
                gst_pad_add_probe(tap, GST_PAD_PROBE_TYPE_BUFFER, on_tap_buffer, st, NULL);
                gst_object_unref(tap);
            }
            g_object_set(G_OBJECT(p), "audio-filter", multistreamer_rg_wrap_filter(filter, st), NULL);
            GstPad* sp = gst_element_get_static_pad(filter, "sink");
            if (sp) {
                gst_pad_add_probe(sp, GST_PAD_PROBE_TYPE_EVENT_DOWNSTREAM, on_filter_event, st, NULL);
                if (use_embedded_eq) {
                    gst_pad_add_probe(sp, GST_PAD_PROBE_TYPE_BUFFER, on_filter_buffer, st, NULL);
                }
                gst_object_unref(sp);
            }
        }
    }
    return p;
}

// multistreamer_gst_set_output stops playback and selects the output: a sound card (an ALSA
// device, or a WASAPI device ID), opened directly, or the normal output when device is empty. It returns
// whether the device could be opened. The sound server may need a moment to
// close it.
static gboolean multistreamer_gst_set_output(GstElement* p, const char* device) {
    gst_element_set_state(p, GST_STATE_NULL);
    const char* null_env = getenv("MULTISTREAMER_NULL_AUDIO");
    if (null_env && strcmp(null_env, "1") == 0) return TRUE;
#ifdef G_OS_WIN32
    gdouble level = 1.0;
    GstElement* vol = multistreamer_gst_out_element(p, "multistreamer-out-volume");
    if (vol) {
        g_object_get(G_OBJECT(vol), "volume", &level, NULL);
        gst_object_unref(vol);
    }
    GstElement* sink = multistreamer_gst_windows_output(device[0] ? device : NULL);
    if (!sink) return FALSE;
    gst_object_ref_sink(sink);
    vol = gst_bin_get_by_name(GST_BIN(sink), "multistreamer-out-volume");
    g_object_set(G_OBJECT(vol), "volume", level, NULL);
    gst_object_unref(vol);
    if (device[0] == '\0') {
        g_object_set(G_OBJECT(p), "audio-sink", sink, NULL);
        gst_object_unref(sink);
        return TRUE;
    }
#else
    if (device[0] == '\0') {
        multistreamer_gst_default_output(p);
        return TRUE;
    }
    GstElement* sink = gst_element_factory_make("alsasink", "multistreamer-direct");
    if (!sink) return FALSE;
    gst_object_ref_sink(sink);
    g_object_set(G_OBJECT(sink), "device", device, NULL);
#endif
    gboolean ok = FALSE;
    for (int i = 0; i < 20 && !ok; i++) {
        if (i > 0) g_usleep(100000);
        ok = gst_element_set_state(sink, GST_STATE_READY) != GST_STATE_CHANGE_FAILURE;
        gst_element_set_state(sink, GST_STATE_NULL);
    }
    if (ok) g_object_set(G_OBJECT(p), "audio-sink", sink, NULL);
    gst_object_unref(sink);
    return ok;
}

static void multistreamer_gst_set_eq_band(GstElement* eq, MultiStreamerGstState* st, gint idx, gdouble gain) {
    if (idx < 0 || idx >= MULTISTREAMER_EQ_BANDS) return;
    if (gain < -24.0) gain = -24.0;
    if (gain > 12.0) gain = 12.0;
    if (st) {
        g_mutex_lock(&st->mu);
        st->eq_gains[idx] = gain;
        st->eq_ver++;
        g_mutex_unlock(&st->mu);
    }
    if (eq) {
        char prop[8];
        g_snprintf(prop, sizeof(prop), "band%d", idx);
        g_object_set(G_OBJECT(eq), prop, gain, NULL);
    }
}

static void multistreamer_gst_set_uri(GstElement* p, MultiStreamerGstState* st, const char* uri, guint64 fade_in) {
    // Use READY (not NULL) to release the current media while keeping the
    // pipeline and its PipeWire/PulseAudio connection alive. Going to NULL
    // would tear down the audio sink and create a new OS-level player entry
    // on every track change, causing dozens of stale entries in notification
    // centres that track MPRIS/PipeWire streams. When the pipeline is still in
    // NULL (initial load), leave it in NULL until the URI is set so the
    // pipeline does not enter READY with an empty URI.
    GST_OBJECT_LOCK(p);
    GstState cur = GST_STATE(p);
    GstState pend = GST_STATE_PENDING(p);
    GST_OBJECT_UNLOCK(p);
    if (cur > GST_STATE_READY || pend > GST_STATE_READY) {
        gst_element_set_state(p, GST_STATE_READY);
    }
    g_mutex_lock(&st->mu);
    st->trim_next = multistreamer_uri_is_whole_track(uri);
    multistreamer_loud_stage(st, uri);
    st->fade_in_next = fade_in;
    for (int b = 0; b < MULTISTREAMER_EQ_BANDS; b++) {
        st->eq_bank[b].z1[0] = st->eq_bank[b].z1[1] = 0.0;
        st->eq_bank[b].z2[0] = st->eq_bank[b].z2[1] = 0.0;
    }
    g_mutex_unlock(&st->mu);
    g_object_set(G_OBJECT(p), "uri", uri, NULL);
}

static void multistreamer_gst_play(GstElement* p)  { gst_element_set_state(p, GST_STATE_PLAYING); }
static void multistreamer_gst_pause(GstElement* p) { gst_element_set_state(p, GST_STATE_PAUSED);  }
static void multistreamer_gst_stop(GstElement* p)  { gst_element_set_state(p, GST_STATE_NULL);    }

static void multistreamer_gst_seek(GstElement* p, gint64 pos_ns) {
    const GstSeekFlags flags = (GstSeekFlags)(GST_SEEK_FLAG_FLUSH | GST_SEEK_FLAG_KEY_UNIT);
    if (gst_element_seek_simple(p, GST_FORMAT_TIME, flags, pos_ns)) return;
    // A pipeline that is still opening its file refuses to seek. Wait for it.
    gst_element_get_state(p, NULL, NULL, GST_SECOND);
    gst_element_seek_simple(p, GST_FORMAT_TIME, flags, pos_ns);
}

static void multistreamer_gst_set_volume(GstElement* p, gdouble v) {
#ifdef G_OS_WIN32
    GstElement* vol = multistreamer_gst_out_element(p, "multistreamer-out-volume");
    if (vol) {
        g_object_set(G_OBJECT(vol), "volume", v, NULL);
        gst_object_unref(vol);
        return;
    }
#endif
    g_object_set(G_OBJECT(p), "volume", v, NULL);
}

static gint64 multistreamer_gst_position(GstElement* p) {
    gint64 v = GST_CLOCK_TIME_NONE;
    gst_element_query_position(p, GST_FORMAT_TIME, &v);
    return v;
}

static gint64 multistreamer_gst_duration(GstElement* p) {
    gint64 v = GST_CLOCK_TIME_NONE;
    gst_element_query_duration(p, GST_FORMAT_TIME, &v);
    return v;
}

// multistreamer_gst_wait_bus blocks until a relevant message arrives on bus or the bus
// begins flushing. Returns the GstMessageType (0 = flushing/unavailable, -1 = ignored).
// For ERROR or APPLICATION messages, *strOut is set to a g_strdup'd string (caller frees).
static gint multistreamer_gst_wait_bus(GstElement* p, GstBus* bus, gchar** strOut) {
    if (!p || !bus) return 0;
    GstMessage* msg = gst_bus_timed_pop_filtered(
        bus,
        GST_CLOCK_TIME_NONE,
        (GstMessageType)(GST_MESSAGE_EOS | GST_MESSAGE_ERROR | GST_MESSAGE_APPLICATION | GST_MESSAGE_STREAM_START)
    );
    if (!msg) return 0;
    gint t = (gint)GST_MESSAGE_TYPE(msg);
    if (t == (gint)GST_MESSAGE_STREAM_START) {
        if (GST_MESSAGE_SRC(msg) != GST_OBJECT(p)) {
            t = -1; // ignore internal child element stream-start
        }
    } else if (t == (gint)GST_MESSAGE_APPLICATION && strOut) {
        const GstStructure* s = gst_message_get_structure(msg);
        if (s && gst_structure_has_name(s, "multistreamer-about-to-finish")) {
            const gchar* u = gst_structure_get_string(s, "uri");
            if (u) *strOut = g_strdup(u);
        } else {
            t = -1;
        }
    } else if (t == (gint)GST_MESSAGE_ERROR && strOut) {
        GError* e = NULL;
        gchar* dbg = NULL;
        gst_message_parse_error(msg, &e, &dbg);
        if (e) {
            if (dbg && dbg[0] != '\0') {
                *strOut = g_strdup_printf("%s [%s]", e->message, dbg);
            } else {
                *strOut = g_strdup(e->message);
            }
            g_error_free(e);
        }
        g_free(dbg);
    }
    gst_message_unref(msg);
    return t;
}

static void multistreamer_gst_wake_bus(GstBus* bus) {
    if (!bus) return;
    gst_bus_set_flushing(bus, FALSE);
    GstStructure* s = gst_structure_new_empty("multistreamer-bus-wake");
    GstMessage* msg = gst_message_new_application(NULL, s);
    if (msg) {
        gst_bus_post(bus, msg);
    }
}

static void multistreamer_gst_unref_bus(GstBus* bus) {
    if (bus) gst_object_unref(bus);
}

static void multistreamer_gst_free(gchar* s) { g_free(s); }

static void multistreamer_gst_destroy(GstElement* p) {
    gst_element_set_state(p, GST_STATE_NULL);
    gst_object_unref(p);
}
*/
import "C"

import (
	"errors"
	"fmt"
	"math"
	"net/url"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
	"unsafe"

	"github.com/sailoukik/MultiStreamer/internal/provider"
	"github.com/sailoukik/MultiStreamer/internal/spectrum"
)

const aacDecoderHelp = "install gstreamer1.0-libav or gstreamer1.0-plugins-bad (Debian/Ubuntu) / gst-libav or gst-plugins-bad (Arch/Fedora)"

const aiffParserHelp = "24/32-bit AIFF playback needs aiffparse: install gstreamer1.0-plugins-bad (Debian/Ubuntu) / gst-plugins-bad (Arch/Fedora)"

var once sync.Once

// Player wraps a GStreamer playbin pipeline for URI-based audio playback.
type Player struct {
	mu            sync.Mutex
	pipeline      *C.GstElement
	bus           *C.GstBus
	eq            *C.GstElement
	st            *C.MultiStreamerGstState
	committedURI  string
	onEOS         func()
	onError       func(error)
	onStreamStart func(string)
	stop          chan struct{}
	busWake       chan struct{}
	cbCh          chan func()
	destroyOnce   sync.Once
	wg            sync.WaitGroup
	cbWg          sync.WaitGroup
}

// New initialises GStreamer once and returns a ready Player.
func New() (*Player, error) {
	return newWithSink("")
}

// newWithSink is New with the audio output replaced by a gst-launch bin
// description. An empty description selects the normal output.
func initGStreamer() {
	once.Do(func() {
		useBundledPlugins()
		C.multistreamer_gst_init()
	})
}

func newWithSink(sinkDesc string) (*Player, error) {
	initGStreamer()
	st := C.multistreamer_gst_state_new()
	p := &Player{
		st:   st,
		stop: make(chan struct{}),
		cbCh: make(chan func(), 16),
	}

	var eq *C.GstElement
	desc := C.CString(sinkDesc)
	defer C.free(unsafe.Pointer(desc))
	pl := C.multistreamer_gst_new(&eq, st, desc) //nolint:gocritic // CGO wrapper triggers false-positive dupSubExpr
	if pl == nil {
		C.multistreamer_gst_state_free(st)
		return nil, fmt.Errorf("gst: playbin3/playbin element unavailable — is gstreamer1.0-plugins-base installed?")
	}
	p.busWake = make(chan struct{}, 1)
	p.bus = C.gst_element_get_bus(pl)
	p.pipeline = pl
	p.eq = eq
	p.cbWg.Add(1)
	go p.callbackLoop()
	p.wg.Add(1)
	go p.busLoop()
	return p, nil
}

// EnsureAACDecoder verifies that a GStreamer AAC decoder plugin (avdec_aac,
// faad, or fdkaacdec) is installed for Apple Music AAC streaming. HTTP source
// handling and ADTS frame parsing have embedded fallbacks (multistreamerhttpsrc and
// multistreameraacparse) so gstreamer1.0-plugins-good is not required.
func EnsureAACDecoder() error {
	initGStreamer()
	if C.multistreamer_gst_has_aac_decoder() == 0 {
		return fmt.Errorf("gst: no GStreamer AAC decoder plugin found — %s", aacDecoderHelp)
	}
	return nil
}

func setElementRank(name string, rank int) {
	initGStreamer()
	cs := C.CString(name)
	defer C.free(unsafe.Pointer(cs))
	C.multistreamer_gst_set_element_rank(cs, C.int(rank))
}

func getElementRank(name string) int {
	initGStreamer()
	cs := C.CString(name)
	defer C.free(unsafe.Pointer(cs))
	return int(C.multistreamer_gst_get_element_rank(cs))
}

func hasElement(name string) bool {
	initGStreamer()
	cs := C.CString(name)
	defer C.free(unsafe.Pointer(cs))
	return C.multistreamer_gst_has_element(cs) != 0
}

func uriIsLoopbackHTTP(uri string) bool {
	if strings.ContainsRune(uri, 0) {
		return false
	}
	cs := C.CString(uri)
	defer C.free(unsafe.Pointer(cs))
	return C.multistreamer_uri_is_loopback_http(cs) != 0
}

// FileURI returns the file:// URI of an absolute path.
func FileURI(path string) string {
	path = filepath.ToSlash(path)
	if !strings.HasPrefix(path, "/") {
		path = "/" + path // C:/Music becomes file:///C:/Music
	}
	return (&url.URL{Scheme: "file", Path: path}).String()
}

// FilePath returns the path of a file:// URI made by FileURI.
func FilePath(uri string) (string, bool) {
	u, err := url.Parse(uri)
	if err != nil || u.Scheme != "file" {
		return "", false
	}
	path := u.Path
	if runtime.GOOS == "windows" {
		path = strings.TrimPrefix(path, "/")
	}
	return filepath.FromSlash(path), true
}

func isAllowedPlayURI(raw string) bool {
	if raw == "" {
		return false
	}
	for i := 0; i < len(raw); i++ {
		if raw[i] < 0x20 || raw[i] == 0x7f {
			return false
		}
	}
	u, err := url.Parse(raw)
	if err != nil || !u.IsAbs() || u.User != nil {
		return false
	}
	switch strings.ToLower(u.Scheme) {
	case "file":
		return (u.Host == "" || strings.EqualFold(u.Host, "localhost")) && u.Path != ""
	case "http":
		host := u.Hostname()
		if host != "127.0.0.1" && !strings.EqualFold(host, "localhost") {
			return false
		}
		if port := u.Port(); port != "" {
			n, perr := strconv.Atoi(port)
			if perr != nil || n < 1 || n > 65535 {
				return false
			}
			if u.Host != host+":"+port {
				return false
			}
		} else if u.Host != host {
			return false
		}
		return uriIsLoopbackHTTP(raw)
	default:
		return false
	}
}

// OnEOS registers a callback fired (in the callback worker) when the stream ends.
func (p *Player) OnEOS(fn func()) {
	p.mu.Lock()
	p.onEOS = fn
	p.mu.Unlock()
}

// OnError registers a callback fired (in a goroutine) on pipeline error.
func (p *Player) OnError(fn func(error)) {
	p.mu.Lock()
	p.onError = fn
	p.mu.Unlock()
}

// OnStreamStart registers a callback fired (in a goroutine) with the URI of the
// gaplessly queued track when it begins playing.
func (p *Player) OnStreamStart(fn func(string)) {
	p.mu.Lock()
	p.onStreamStart = fn
	p.mu.Unlock()
}

// SetNextURI pre-stages the next URI to be handed to playbin on about-to-finish
// for gapless track transitions. Pass "" to clear any staged URI.
func (p *Player) SetNextURI(uri string) {
	var cs *C.char
	if uri != "" {
		if !isAllowedPlayURI(uri) {
			return
		}
		cs = C.CString(uri)
		defer C.free(unsafe.Pointer(cs))
	}
	p.mu.Lock()
	if p.st != nil {
		C.multistreamer_gst_state_set_next_uri(p.st, cs)
	}
	p.mu.Unlock()
}

// PlayURI loads the given URI (file:// or loopback http://) and starts playback.
func (p *Player) PlayURI(uri string) { p.playURIs(uri, "", 0) }

// FadeIn plays uri like PlayURI, rising from silence over d. It needs SetFloat.
func (p *Player) FadeIn(uri string, d time.Duration) { p.playURIs(uri, "", d) }

// FadeOut lowers the current track to silence between two positions in it.
// Equal positions cancel the fade. It needs SetFloat.
func (p *Player) FadeOut(from, to time.Duration) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.st != nil {
		C.multistreamer_set_fade_out(p.st, C.guint64(max(0, from)), C.guint64(max(0, to))) //nolint:gosec // not negative
	}
}

// SetFloat prepares the engine for fades by processing in 32-bit float.
func (p *Player) SetFloat(on bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.st != nil {
		var b C.gboolean
		if on {
			b = 1
		}
		C.multistreamer_set_float(p.st, b)
	}
}

// SetLoudness gives the measured gain (dB) and peak of a file without tags. It
// takes effect the next time uri is loaded, while ReplayGain is on.
func (p *Player) SetLoudness(uri string, gain, peak float64) {
	cs := C.CString(uri)
	defer C.free(unsafe.Pointer(cs))
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.st != nil {
		C.multistreamer_loud_set(p.st, cs, C.gdouble(gain), C.gdouble(peak))
	}
}

// playURIs is PlayURI with the gapless successor staged before playback starts.
func (p *Player) playURIs(uri, next string, fadeIn time.Duration) {
	if !isAllowedPlayURI(uri) || (next != "" && !isAllowedPlayURI(next)) {
		return
	}
	cs, cn := C.CString(uri), C.CString(next)
	defer C.free(unsafe.Pointer(cs))
	defer C.free(unsafe.Pointer(cn))
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.pipeline == nil {
		return
	}
	if p.st != nil {
		C.multistreamer_gst_state_set_next_uri(p.st, cn)
	}
	p.committedURI = ""
	C.multistreamer_gst_set_uri(p.pipeline, p.st, cs, C.guint64(max(0, fadeIn))) //nolint:gosec // not negative
	C.multistreamer_gst_play(p.pipeline)
	p.wakeBus()
}

// Play resumes a paused pipeline.
func (p *Player) Play() {
	p.mu.Lock()
	if p.pipeline != nil {
		C.multistreamer_gst_play(p.pipeline)
		p.wakeBus()
	}
	p.mu.Unlock()
}

func (p *Player) wakeBus() {
	select {
	case p.busWake <- struct{}{}:
	default:
	}
}

// Pause pauses the pipeline.
func (p *Player) Pause() {
	p.mu.Lock()
	if p.pipeline != nil {
		C.multistreamer_gst_pause(p.pipeline)
	}
	p.mu.Unlock()
}

// Stop resets the pipeline to NULL state, releasing network connections.
func (p *Player) Stop() {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.pipeline == nil {
		return
	}
	if p.st != nil {
		C.multistreamer_gst_state_set_next_uri(p.st, nil)
	}
	p.committedURI = ""
	C.multistreamer_gst_stop(p.pipeline)
}

// Seek seeks to the given position within the current stream.
func (p *Player) Seek(pos time.Duration) {
	p.mu.Lock()
	if p.pipeline != nil {
		C.multistreamer_gst_seek(p.pipeline, C.gint64(pos.Nanoseconds()))
	}
	p.mu.Unlock()
}

// SetOutput stops playback and selects a sound card to play to directly (an ALSA
// device or a WASAPI device ID), or the normal output when device is empty.
func (p *Player) SetOutput(device string) error {
	if device != "" {
		if err := checkExclusive(device); err != nil {
			return err
		}
	}
	cs := C.CString(device)
	defer C.free(unsafe.Pointer(cs))
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.pipeline == nil {
		return nil
	}
	if p.st != nil {
		C.multistreamer_gst_state_set_next_uri(p.st, nil)
	}
	p.committedURI = ""
	if C.multistreamer_gst_set_output(p.pipeline, cs) == 0 {
		return errors.New("the device is busy or cannot be opened")
	}
	return nil
}

// SetVolume sets playback volume in [0.0, 1.0].
func (p *Player) SetVolume(v float64) {
	if math.IsNaN(v) {
		v = 0
	}
	v = min(max(v, 0), 1)
	p.mu.Lock()
	if p.pipeline != nil {
		C.multistreamer_gst_set_volume(p.pipeline, C.gdouble(v))
	}
	p.mu.Unlock()
}

// SetSpectrum starts or stops collecting samples for Spectrum.
func (p *Player) SetSpectrum(on bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.st != nil {
		var b C.gboolean
		if on {
			b = 1
		}
		C.multistreamer_tap_enable(p.st, b)
	}
}

// Spectrum returns n bar levels (0 to 1, low to high frequency) for the audio
// being heard now, or nil when there is none.
func (p *Player) Spectrum(n int) []float64 {
	samples, rate := p.heard()
	return spectrum.Levels(samples, rate, n)
}

func (p *Player) heard() ([]float32, int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.pipeline == nil || p.st == nil {
		return nil, 0
	}
	rate := C.multistreamer_tap_rate(p.st)
	if rate <= 0 {
		return nil, 0
	}
	buf := make([]float32, spectrum.WindowSize(int(rate)))
	if C.multistreamer_tap_read(p.pipeline, p.st, rate, (*C.gfloat)(unsafe.Pointer(&buf[0])), C.guint(len(buf))) == 0 { //nolint:gosec // buffer and length match
		return nil, 0
	}
	return buf, int(rate)
}

// ReplayGain modes for SetReplayGain.
const (
	ReplayGainOff   = int(C.MULTISTREAMER_RG_OFF)
	ReplayGainTrack = int(C.MULTISTREAMER_RG_TRACK)
	ReplayGainAlbum = int(C.MULTISTREAMER_RG_ALBUM)
)

// SetReplayGain applies the loudness tags of each stream. Unknown modes count
// as off.
func (p *Player) SetReplayGain(mode int) {
	if mode != ReplayGainTrack && mode != ReplayGainAlbum {
		mode = ReplayGainOff
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.pipeline != nil {
		C.multistreamer_gst_set_replaygain(p.st, C.gint(mode))
	}
}

// SetEqualizer sets the 10-band equalizer gains in dB (clamped to [-24, +12]).
// Pass nil or an empty slice to reset all 10 bands to 0 dB.
func (p *Player) SetEqualizer(gains []float64) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.pipeline == nil {
		return
	}
	for i := range 10 {
		gain := 0.0
		if i < len(gains) && !math.IsNaN(gains[i]) && !math.IsInf(gains[i], 0) {
			gain = gains[i]
		}
		C.multistreamer_gst_set_eq_band(p.eq, p.st, C.gint(i), C.gdouble(gain))
	}
}

// Position returns the current playback position (0 if unknown).
func (p *Player) Position() time.Duration {
	p.mu.Lock()
	if p.pipeline == nil {
		p.mu.Unlock()
		return 0
	}
	ns := int64(C.multistreamer_gst_position(p.pipeline))
	p.mu.Unlock()
	if ns < 0 {
		return 0
	}
	return time.Duration(ns)
}

// Duration returns total stream duration (0 if unknown or live).
func (p *Player) Duration() time.Duration {
	p.mu.Lock()
	if p.pipeline == nil {
		p.mu.Unlock()
		return 0
	}
	ns := int64(C.multistreamer_gst_duration(p.pipeline))
	p.mu.Unlock()
	if ns < 0 {
		return 0
	}
	return time.Duration(ns)
}

// Destroy shuts down the bus poller and frees the GStreamer pipeline.
func (p *Player) Destroy() {
	p.destroyOnce.Do(func() {
		close(p.stop)
		p.mu.Lock()
		bus := p.bus
		p.mu.Unlock()
		C.multistreamer_gst_wake_bus(bus)
		p.wg.Wait()
		p.cbWg.Wait()
		p.mu.Lock()
		if p.bus != nil {
			C.multistreamer_gst_unref_bus(p.bus)
			p.bus = nil
		}
		if p.pipeline != nil {
			C.multistreamer_gst_destroy(p.pipeline)
			p.pipeline = nil
		}
		p.eq = nil
		if p.st != nil {
			C.multistreamer_gst_state_free(p.st)
			p.st = nil
		}
		p.mu.Unlock()
	})
}

func (p *Player) callbackLoop() {
	defer p.cbWg.Done()
	for {
		select {
		case <-p.stop:
			return
		case fn := <-p.cbCh:
			select {
			case <-p.stop:
				return
			default:
			}
			if fn != nil {
				fn()
			}
		}
	}
}

func (p *Player) dispatchCallback(fn func()) {
	if fn == nil {
		return
	}
	select {
	case <-p.stop:
	case p.cbCh <- fn:
	}
}

func (p *Player) busLoop() {
	defer p.wg.Done()
	pipeline := p.pipeline
	bus := p.bus
	for {
		select {
		case <-p.stop:
			return
		default:
		}
		var strOut *C.gchar
		t := C.multistreamer_gst_wait_bus(pipeline, bus, &strOut) //nolint:gocritic // false positive: CGO AST confuses dupSubExpr
		if t == 0 {
			select {
			case <-p.stop:
				return
			case <-p.busWake:
			}
			continue
		}
		if t < 0 {
			if strOut != nil {
				C.multistreamer_gst_free(strOut)
			}
			continue
		}
		p.handleBusMessage(C.GstMessageType(t), strOut)
	}
}

func (p *Player) handleBusMessage(msgType C.GstMessageType, strOut *C.gchar) {
	switch msgType {
	case C.GST_MESSAGE_APPLICATION:
		var uri string
		if strOut != nil {
			uri = C.GoString((*C.char)(unsafe.Pointer(strOut)))
			C.multistreamer_gst_free(strOut)
		}
		if uri != "" {
			p.mu.Lock()
			p.committedURI = uri
			p.mu.Unlock()
		}
	case C.GST_MESSAGE_STREAM_START:
		p.mu.Lock()
		var cb func(string)
		uri := p.committedURI
		if uri != "" {
			p.committedURI = ""
			cb = p.onStreamStart
		}
		p.mu.Unlock()
		if cb != nil {
			p.dispatchCallback(func() { cb(uri) })
		}
	case C.GST_MESSAGE_EOS:
		p.mu.Lock()
		cb := p.onEOS
		p.mu.Unlock()
		if cb != nil {
			p.dispatchCallback(cb)
		}
	case C.GST_MESSAGE_ERROR:
		var msg string
		if strOut != nil {
			msg = provider.Clean(C.GoString((*C.char)(unsafe.Pointer(strOut))))
			C.multistreamer_gst_free(strOut)
		}
		// gst-libav's AIFF demuxer only handles 16-bit, and playbin picks it
		// only when aiffparse (plugins-bad) is missing. The debug text names
		// the failing element; the pipeline URI may already be the next track.
		if strings.Contains(msg, "avdemux_aiff") && !hasElement("aiffparse") {
			msg = fmt.Sprintf("%s (%s)", msg, aiffParserHelp)
		} else if strings.Contains(msg, "No suitable plugins found") || strings.Contains(msg, "missing a plug-in") {
			msg = fmt.Sprintf("%s (%s)", msg, aacDecoderHelp)
		}
		p.mu.Lock()
		cb := p.onError
		p.mu.Unlock()
		if cb != nil {
			p.dispatchCallback(func() { cb(fmt.Errorf("gst: %s", msg)) })
		}
	}
}
