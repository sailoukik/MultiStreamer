#ifndef MULTISTREAMER_SINK_DARWIN_H
#define MULTISTREAMER_SINK_DARWIN_H

#ifdef __cplusplus
extern "C" {
#endif

#include <stdint.h>

typedef void* multistreamer_darwinsink_t;

typedef void (*multistreamer_darwinsink_eos_cb_t)(uintptr_t user_data);
typedef void (*multistreamer_darwinsink_err_cb_t)(uintptr_t user_data, char* err_msg);
typedef void (*multistreamer_darwinsink_stream_start_cb_t)(uintptr_t user_data, char* uri);

multistreamer_darwinsink_t multistreamer_darwinsink_create(uintptr_t user_data, multistreamer_darwinsink_eos_cb_t on_eos, multistreamer_darwinsink_err_cb_t on_err, multistreamer_darwinsink_stream_start_cb_t on_stream_start);
void multistreamer_darwinsink_play_uri(multistreamer_darwinsink_t handle, const char* uri);
void multistreamer_darwinsink_set_next_uri(multistreamer_darwinsink_t handle, const char* uri);
void multistreamer_darwinsink_play(multistreamer_darwinsink_t handle);
void multistreamer_darwinsink_pause(multistreamer_darwinsink_t handle);
void multistreamer_darwinsink_stop(multistreamer_darwinsink_t handle);
void multistreamer_darwinsink_seek(multistreamer_darwinsink_t handle, double seconds);
void multistreamer_darwinsink_set_volume(multistreamer_darwinsink_t handle, float volume);
void multistreamer_darwinsink_set_eq(multistreamer_darwinsink_t handle, const double* gains_db, int count);
double multistreamer_darwinsink_position(multistreamer_darwinsink_t handle);
void multistreamer_darwinsink_destroy(multistreamer_darwinsink_t handle);

#ifdef __cplusplus
}
#endif

#endif // MULTISTREAMER_SINK_DARWIN_H
