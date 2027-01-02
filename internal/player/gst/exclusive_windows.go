//go:build windows && cgo

package gst

/*
#cgo LDFLAGS: -lole32
#define COBJMACROS
#include <initguid.h>
#include <windows.h>
#include <mmdeviceapi.h>
#include <audioclient.h>
#include <glib.h>

static const GUID multistreamer_pcm = {1, 0, 0x10, {0x80, 0, 0, 0xaa, 0, 0x38, 0x9b, 0x71}};

static WAVEFORMATEXTENSIBLE multistreamer_format(WORD container, WORD bits, DWORD rate) {
    WAVEFORMATEXTENSIBLE f = {0};
    f.Format.wFormatTag = WAVE_FORMAT_EXTENSIBLE;
    f.Format.nChannels = 2;
    f.Format.nSamplesPerSec = rate;
    f.Format.wBitsPerSample = container;
    f.Format.nBlockAlign = 2 * container / 8;
    f.Format.nAvgBytesPerSec = rate * f.Format.nBlockAlign;
    f.Format.cbSize = sizeof(WAVEFORMATEXTENSIBLE) - sizeof(WAVEFORMATEX);
    f.Samples.wValidBitsPerSample = bits;
    f.dwChannelMask = 3; // front left and right
    f.SubFormat = multistreamer_pcm;
    return f;
}

// Opens a device exclusively for a moment, silently, and returns how that went.
static HRESULT multistreamer_probe_exclusive(const char* id) {
    static const WORD sizes[][2] = {{32, 32}, {32, 24}, {24, 24}, {16, 16}};
    static const DWORD rates[] = {48000, 44100, 96000};
    HRESULT com = CoInitializeEx(NULL, COINIT_MULTITHREADED);
    IMMDeviceEnumerator* all = NULL;
    IMMDevice* device = NULL;
    wchar_t* wide = (wchar_t*)g_utf8_to_utf16(id, -1, NULL, NULL, NULL);
    HRESULT hr = wide ? CoCreateInstance(&CLSID_MMDeviceEnumerator, NULL, CLSCTX_ALL, &IID_IMMDeviceEnumerator, (void**)&all) : E_INVALIDARG;
    if (SUCCEEDED(hr)) hr = IMMDeviceEnumerator_GetDevice(all, wide, &device);
    if (SUCCEEDED(hr)) {
        hr = AUDCLNT_E_UNSUPPORTED_FORMAT;
        for (int i = 0; i < 12 && hr == AUDCLNT_E_UNSUPPORTED_FORMAT; i++) {
            WAVEFORMATEXTENSIBLE f = multistreamer_format(sizes[i % 4][0], sizes[i % 4][1], rates[i / 4]);
            IAudioClient* client = NULL;
            REFERENCE_TIME period = 100000;
            hr = IMMDevice_Activate(device, &IID_IAudioClient, CLSCTX_ALL, NULL, (void**)&client);
            if (FAILED(hr)) break;
            hr = IAudioClient_IsFormatSupported(client, AUDCLNT_SHAREMODE_EXCLUSIVE, &f.Format, NULL);
            if (hr == S_OK) {
                IAudioClient_GetDevicePeriod(client, &period, NULL);
                hr = IAudioClient_Initialize(client, AUDCLNT_SHAREMODE_EXCLUSIVE, 0, period, period, &f.Format, NULL);
                // The device was opened; only the buffer needs another length.
                if (hr == AUDCLNT_E_BUFFER_SIZE_NOT_ALIGNED) hr = S_OK;
            } else if (hr == S_FALSE) {
                hr = AUDCLNT_E_UNSUPPORTED_FORMAT;
            }
            IAudioClient_Release(client);
        }
    }
    if (device) IMMDevice_Release(device);
    if (all) IMMDeviceEnumerator_Release(all);
    g_free(wide);
    if (SUCCEEDED(com)) CoUninitialize();
    return hr;
}
*/
import "C"

import (
	"errors"
	"fmt"
	"unsafe"
)

// Results of IAudioClient::Initialize.
const (
	audclntUnsupportedFormat   = 0x88890008
	audclntDeviceInUse         = 0x8889000A
	audclntExclusiveNotAllowed = 0x8889000E
)

// checkExclusive reports whether Windows lets this program open a device
// exclusively. wasapi2sink has to be asked beforehand: when it may not, it plays
// through the Windows mixer instead, without saying so.
func checkExclusive(device string) error {
	cs := C.CString(device)
	defer C.free(unsafe.Pointer(cs))
	return exclusiveError(uint32(C.multistreamer_probe_exclusive(cs))) //nolint:gosec // an HRESULT is a bit pattern
}

func exclusiveError(hr uint32) error {
	switch {
	case hr == 0:
		return nil
	case hr == audclntExclusiveNotAllowed:
		return errors.New("Windows does not allow it; in the device's properties, under Advanced, let applications take exclusive control") //nolint:staticcheck // Windows is a name
	case hr == audclntDeviceInUse:
		return errors.New("another program is using the device exclusively")
	case hr == audclntUnsupportedFormat:
		return errors.New("the device offers no format for exclusive use")
	}
	return fmt.Errorf("the device cannot be opened (code 0x%08X)", hr)
}
