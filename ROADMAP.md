# Roadmap

The goal: play any supported streaming service and a local FLAC library from one terminal
interface, each at the highest quality its source provides.

Each milestone must build, pass tests and CI, and be merged before the next one starts.

- [x] **M0: Foundation.** Fork, release settings, docs, CI.
- [x] **M1: Local playback quality.** Gapless playback for local files, ReplayGain from tags,
  and a true format readout (codec, bit depth, sample rate). Leave samples unprocessed when
  EQ, gain and volume are neutral.
- [x] **M2: One library, many sources.** A source layer that combines providers, so search,
  queue and library can mix local and streamed tracks in one run.
- [x] **M3: Navidrome / Subsonic.** Browse, search and stream original files without transcoding.
  Still open: album art (its URLs carry the login, so they need a safe route), and reporting plays
  to the server.
- [x] **M4: Spectrum visualizer.** Real-time FFT display.
- [x] **M5: Crossfade and loudness.** Optional crossfade, and LUFS analysis for untagged files.
- [ ] **M6: Spotify.** Starts with a short study of playback options, their quality limits and
  their terms. Needs a Premium account. Postponed; the study favours a
  separate mode that controls Spotify's own Soloist player, because Spotify does not allow its
  music to be combined with other sources.
- [ ] **M7: Apple Music in the shared source layer.** Built: `--hybrid` puts your own files and Apple
  Music in one search, library and queue. Still to do: a trial with a real account.
- [ ] **M8: Semantic Vibe Mode.** Search the local library by mood with local embeddings. Also fix
  Vibe Mode's local index, which MultiStreamer never builds because it checks for the wrong provider name.

- [x] **M9: YouTube Music without an account.** `--youtube` puts YouTube Music and local files in one
  search and queue. yt-dlp fetches the audio.
- [x] **M10: Exclusive output.** `:exclusive on` bypasses PipeWire and plays to the DAC at each track's
  own rate.
- [x] **M11: Large lyrics.** Word-by-word highlighting in large type, and seeking by clicking a word or line.
  Large type needs Kitty or Ghostty, and fontconfig; other terminals show the same lyrics in their own font.
- [x] **M12: A tidy library (2.8.0).** Separate searches per source, local artist and album search, `F5` to refresh,
  `:organize` for Artist/Album folders, quality badges, and a cheatsheet.
- [x] **M13: Windows catches up (2.9.0).** Windows uses the same GStreamer engine as Linux, which comes with the
  download: gapless, crossfade, ReplayGain, spectrum, exclusive output, YouTube Music and Navidrome.

## Known limits

- Exclusive output on Windows has not been tried on real hardware yet.
- Large lyrics need a terminal with the Kitty graphics protocol, and no common Windows terminal has all of it.
- Not every song has word timings on LRCLIB. Without them, whole lines light up.
- YouTube Music is lossy: about 130 kbps Opus without an account. It depends on yt-dlp, which stops
  working from time to time when YouTube changes, until yt-dlp is updated.
- Apple Music streams through MultiStreamer are AAC, up to 256 kbps. Lossless is not available.
- Apple Music needs a developer token from a paid Apple Developer account. The downloads do not contain one.

## Later

MPD protocol bridge, Kitty graphics album art, listening stats, radio and podcasts.
