package player

import (
	"errors"
	"time"

	"github.com/sailoukik/MultiStreamer/internal/provider"
)

// Repeat mode constants matching MusicKit.PlayerRepeatMode values.
const (
	RepeatModeOff = 0 // no repeat
	RepeatModeOne = 1 // repeat current track
	RepeatModeAll = 2 // repeat entire queue
)

var ErrAudioBitrateSavedPreferenceOnly = errors.New("audio bitrate saved as preference; backend cannot change bitrate at runtime")

// EQBand describes a single parametric equalizer band.
// Gain is in dB (-12.0 to +12.0). Frequency is in Hz. Q is the quality factor.
type EQBand struct {
	Frequency float64 `json:"frequency"`
	Q         float64 `json:"q"`
	Gain      float64 `json:"gain"`
}

// DefaultEQBands returns the 10 standard ISO bands with flat (0 dB) gain.
func DefaultEQBands() []EQBand {
	freqs := []float64{32, 64, 125, 250, 500, 1000, 2000, 4000, 8000, 16000}
	bands := make([]EQBand, len(freqs))
	for i, f := range freqs {
		bands[i] = EQBand{Frequency: f, Q: 1.46, Gain: 0}
	}
	return bands
}

type State struct {
	// PlayID changes on a new play, including repeats of the same track.
	// Seeks and resumes keep it. Players without this signal leave it zero.
	PlayID      uint64
	Track       *provider.Track
	Playing     bool
	Loading     bool // true when MusicKit playbackState is loading/buffering
	Position    time.Duration
	Volume      float64  // 0.0–1.0
	Output      string   // what a card in exclusive use runs at, such as "JA11 24/96"; "" otherwise
	Bitrate     int      // streaming bitrate in kbps; 0 = unknown
	RepeatMode  int      // RepeatModeOff / RepeatModeOne / RepeatModeAll
	ShuffleMode bool     // true = shuffle on
	Error       string   // non-empty when JS reports a playback error
	Logs        []string // debug-only log entries since the last delivered state (not shown in status bar)
	SkippedID   string   // catalog/library ID of a track JS silently skipped (unavailable/restricted)
}

type Player interface {
	Play() error
	Pause() error
	Stop() error
	Next() error
	Previous() error
	Seek(position time.Duration) error
	SetVolume(v float64) error
	SetAudioBitrate(kbps int) error
	// SetQueue replaces the playback queue with the given catalog track IDs and
	// starts playback from the first entry.
	SetQueue(ids []string) error
	// SetPlaylist queues a library playlist by its ID (e.g. "p.XXXXX") and starts
	// playback from startIdx. This avoids per-song catalog ID resolution.
	SetPlaylist(playlistID string, startIdx int) error
	// AppendQueue adds the given track IDs to the end of the current queue
	// without interrupting playback. If nothing is playing it starts playback.
	AppendQueue(ids []string) error
	// SetRepeat sets the repeat mode: 0=off, 1=one, 2=all.
	SetRepeat(mode int) error
	// SetShuffle enables or disables shuffle playback.
	SetShuffle(on bool) error
	// SetEqualizer applies the given 10-band parametric EQ. Pass nil to bypass.
	SetEqualizer(bands []EQBand) error
	// RemoveFromQueue removes the track at idx from the queue without
	// interrupting playback of any other track.
	RemoveFromQueue(idx int) error
	// MoveInQueue moves the track at from to position to.
	MoveInQueue(from, to int) error
	// ClearQueue empties the queue and stops playback.
	ClearQueue() error
	GetState() (*State, error)
	Subscribe() <-chan State
	Close() error
}

// NextQueuer is implemented by players that need a dedicated "play next"
// call. MusicKit's live queue cannot be reordered, so AppendQueue followed by
// MoveInQueue would only reorder the view there (#161). Players that own their
// queue do not need it.
type NextQueuer interface {
	// PlayNext inserts the given track IDs straight after the current track.
	PlayNext(ids []string) error
}

// ReplayGain modes. ReplayGainOff leaves samples untouched.
const (
	ReplayGainOff   = "off"
	ReplayGainTrack = "track"
	ReplayGainAlbum = "album"
)

// ReplayGainer is implemented by players that can level loudness from the
// ReplayGain tags in the files they play.
type ReplayGainer interface {
	SetReplayGain(mode string) error
}

// Crossfader is implemented by players that can overlap one track with the next.
// Zero turns it off, for gapless changes.
type Crossfader interface {
	SetCrossfade(d time.Duration) error
}

// ExclusiveOutput is implemented by players that can take over a sound card and
// play to it directly, at each track's own sample rate.
type ExclusiveOutput interface {
	// ExclusiveCard checks that a card is connected, or finds the one in use when
	// name is empty. ownVolume reports whether it is known to have a volume control
	// of its own; without one it plays at full level.
	ExclusiveCard(name string) (card string, ownVolume bool, err error)
	// SetExclusive takes over a card, or goes back to shared output when it is "".
	SetExclusive(card string) error
}

// Visualizer is implemented by players that can show what is being heard.
type Visualizer interface {
	SetSpectrum(on bool)
	// Spectrum returns n levels from 0 to 1, from low to high frequency, or nil
	// when nothing is being heard.
	Spectrum(n int) []float64
}

// QueueSnapshot is a queue and the place reached in it.
type QueueSnapshot struct {
	Tracks      []provider.Track
	Index       int
	Position    time.Duration
	RepeatMode  int
	ShuffleMode bool
}

// QueueRestorer is implemented by players whose queue can be saved when MultiStreamer
// closes and brought back later (#321).
type QueueRestorer interface {
	// QueueSnapshot returns the current queue. It still works after Close.
	QueueSnapshot() QueueSnapshot
	// RestoreQueue replaces the queue and leaves it paused at the saved
	// position. Nothing is streamed until Play.
	RestoreQueue(q QueueSnapshot) error
}
