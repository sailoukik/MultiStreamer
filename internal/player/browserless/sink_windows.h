#ifndef MULTISTREAMER_SINK_WINDOWS_H
#define MULTISTREAMER_SINK_WINDOWS_H

#include <stdint.h>

#ifdef __cplusplus
extern "C" {
#endif

typedef void* multistreamer_winsink_t;

typedef void (*multistreamer_winsink_eos_cb_t)(uintptr_t user_data);
typedef void (*multistreamer_winsink_err_cb_t)(uintptr_t user_data, char* err_msg);
typedef void (*multistreamer_winsink_stream_start_cb_t)(uintptr_t user_data, char* uri_utf8);

// multistreamer_winsink_create returns a sink that decodes the ADTS AAC stream at a
// loopback URL with Media Foundation and plays the PCM through waveOut.
multistreamer_winsink_t multistreamer_winsink_create(
    uintptr_t user_data,
    multistreamer_winsink_eos_cb_t on_eos,
    multistreamer_winsink_err_cb_t on_err,
    multistreamer_winsink_stream_start_cb_t on_stream_start);
void multistreamer_winsink_play_uri(multistreamer_winsink_t handle, const char* uri_utf8);
void multistreamer_winsink_set_next_uri(multistreamer_winsink_t handle, const char* uri_utf8);
void multistreamer_winsink_play(multistreamer_winsink_t handle);
void multistreamer_winsink_pause(multistreamer_winsink_t handle);
void multistreamer_winsink_stop(multistreamer_winsink_t handle);
void multistreamer_winsink_seek(multistreamer_winsink_t handle, double seconds);
void multistreamer_winsink_set_volume(multistreamer_winsink_t handle, double volume);
// multistreamer_winsink_set_eq sets gains in dB for the 10 bands, lowest first.
void multistreamer_winsink_set_eq(multistreamer_winsink_t handle, const double* gains_db, int count);
// multistreamer_winsink_position returns seconds of audio played since the last play_uri.
double multistreamer_winsink_position(multistreamer_winsink_t handle);
void multistreamer_winsink_destroy(multistreamer_winsink_t handle);

#ifdef __cplusplus
}
#endif

#endif // MULTISTREAMER_SINK_WINDOWS_H
