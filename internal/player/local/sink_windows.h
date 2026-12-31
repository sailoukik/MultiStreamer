#ifndef MULTISTREAMER_LOCAL_SINK_WINDOWS_H
#define MULTISTREAMER_LOCAL_SINK_WINDOWS_H

#include <stdint.h>

#ifdef __cplusplus
extern "C" {
#endif

typedef void* multistreamer_localsink_t;

typedef void (*multistreamer_localsink_eos_cb_t)(uintptr_t user_data, uint64_t gen);
typedef void (*multistreamer_localsink_err_cb_t)(uintptr_t user_data, uint64_t gen, char* err_msg);

multistreamer_localsink_t multistreamer_localsink_create(uintptr_t user_data, multistreamer_localsink_eos_cb_t on_eos, multistreamer_localsink_err_cb_t on_err);
// multistreamer_localsink_load opens path_utf8, resolves its duration (out_duration_sec),
// and starts playback when autoplay != 0. On failure it writes an error message
// into err_buf and returns non-zero.
int multistreamer_localsink_load(multistreamer_localsink_t handle, const char* path_utf8, uint64_t gen, int autoplay, double* out_duration_sec, char* err_buf, int err_buf_len);
void multistreamer_localsink_play(multistreamer_localsink_t handle);
void multistreamer_localsink_pause(multistreamer_localsink_t handle);
void multistreamer_localsink_stop(multistreamer_localsink_t handle);
void multistreamer_localsink_seek(multistreamer_localsink_t handle, double seconds);
void multistreamer_localsink_set_volume(multistreamer_localsink_t handle, double volume);
void multistreamer_localsink_set_eq(multistreamer_localsink_t handle, const double* gains_db, int count);
void multistreamer_localsink_unload(multistreamer_localsink_t handle);
double multistreamer_localsink_position(multistreamer_localsink_t handle);
double multistreamer_localsink_duration(multistreamer_localsink_t handle);
int multistreamer_localsink_is_playing(multistreamer_localsink_t handle);
// multistreamer_localsink_sample_format returns the negotiated PCM sample layout for
// the active stream ("F32", "S32", "S24", "S16"), or "" if none is open.
const char* multistreamer_localsink_sample_format(multistreamer_localsink_t handle);
void multistreamer_localsink_destroy(multistreamer_localsink_t handle);

#ifdef __cplusplus
}
#endif

#endif // MULTISTREAMER_LOCAL_SINK_WINDOWS_H
