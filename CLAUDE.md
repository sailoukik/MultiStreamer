# MultiStreamer

Terminal music player in Go (Bubble Tea v2 + GStreamer through cgo). Author: Sai Loukik. It grew out of an
MIT-licensed project credited in `NOTICE`. Goal: local lossless files and streaming services in one TUI, each
at the best quality its source offers. Linux is the main target; CI also covers macOS and Windows.

## Status

Done: M0 (foundation), M1 (local playback quality), M2 (one library, many sources),
M3 (Navidrome / Subsonic), M4 (spectrum visualizer), M5 (crossfade and loudness), M9 (YouTube Music), M10 (exclusive output),
M11 (large word-synced lyrics),
M12 (tidy library), M13 (Windows uses the same engine). In progress: **M7 (Apple Music with local files)**, which still needs a
trial with a real account. M6 (Spotify) is postponed. Plan: `ROADMAP.md`.
Update this section and the roadmap when a milestone is finished.

## Commands

```sh
make build                                   # builds ./multistreamer
go test ./...                                # all tests
go test ./internal/player/... -count=1       # audio engine only
go vet ./... && golangci-lint run            # CI pins golangci-lint v2.11.4
./multistreamer --demo                               # interface with fake data
MULTISTREAMER_NULL_AUDIO=1 ./multistreamer --local --music-dir DIR   # no sound output
```

- MultiStreamer keeps its config in `$HOME/.config/multistreamer` and ignores `XDG_CONFIG_HOME`. For trial runs set
  `HOME` to a scratch directory, or the run overwrites the real settings.
- Tests that decode AAC fail without `gst-libav` (or another GStreamer AAC decoder).
- If you change `XDG_CACHE_HOME` for tests, GStreamer rescans its plugins on first use, which
  takes over a minute. Reuse that cache directory, or set `GST_REGISTRY`.

Live Subsonic test, only against a throwaway server (it writes playlists and stars). Library: album
"Alpha" by Ann (`Hi Res`, FLAC 24/96, 20 s; `Second Song`, FLAC, 6 s) and one other track:

```sh
SUBSONIC_TEST_URL=http://127.0.0.1:14533 SUBSONIC_TEST_PASSWORD=... SUBSONIC_TEST_FILE=.../1.flac \
  go test -run TestLiveServer -v ./internal/provider/subsonic
```

## Architecture

- `cmd/root.go`: flags and startup. Separate paths for `--local`, `--demo` and Apple Music
  (`browserless_flow.go`).
- `internal/provider/provider.go`: `Provider` interface (search, library, playlists) and `Track`.
  Implementations: `apple`, `local`, `demo`.
- `internal/provider/multi`: combines sources and routes each ID to its owner by prefix. IDs are
  never rewritten, so a new source needs its own prefix (`local:`, `local-album:`, `local-artist:`, `subsonic*:` and `ytm*:` are taken).
  A failing source becomes a warning while any other works. Used by `--local`, `--subsonic` and `--youtube`; add sources in `cmd/root.go`.
- `internal/provider/local/search.go`: local search, and album and artist IDs. `internal/tui/search_scope.go`: which
  source a search covers (`multi.SearchIn`). `internal/tui/music_folder.go`: refreshing (`F5`).
  Bump `scanCacheVersion` when a new tag is read, or files already scanned never get it.
- `internal/provider/local/organize.go`: `:organize`. It moves the user's own files, so it must never overwrite, must
  write the undo list before moving, and must skip files in use. Try changes on a scratch folder only. `cmd/refresh.go`
  drives it, and `UpdateLibrary` in every player and `followMoves` in the TUI give queued songs their new path.
- `internal/tui/views/cheatsheet.go`: the `?` panel. README.md holds the same list, and a test compares them.
- `internal/provider/subsonic`: API client, provider and relay. The relay serves original files on
  loopback under `/range/`, which makes the engine use the seekable `souphttpsrc`. Server URLs
  carry the login, so never put them in a `Track`, an error or a log.
- `internal/provider/ytmusic`: YouTube Music without an account. `client.go` reads the web player's API
  by searching for named parts, because its layout changes. `relay.go` runs yt-dlp, keeps the last three
  songs in memory (never on disk) and serves them on loopback while they arrive. yt-dlp must do the
  download itself: its URLs answer 403 to other clients.
- `cmd/hybrid_library.go`: `--hybrid` combines the music folder with Apple Music. `local:` IDs hold file
  paths, so they must never reach Apple; `browserless/own_files_test.go` checks the requests.
- `internal/player/player.go`: `Player` interface (transport, queue, EQ). Implementations:
  `browserless` (Apple Music), `local`, `demo`.
- `internal/player/gst/player.go`: GStreamer pipeline for Linux and Windows, mostly C in the cgo preamble.
  `SetNextURI` + `OnStreamStart` give gapless changes. ReplayGain runs in the audio filter, in
  32-bit float; with it off, samples pass through unchanged. `output_test.go` checks the exact
  output samples, so extend it when touching the filter chain.
  It only accepts `file://` and loopback `http://` URIs, and disables remote HTTP sources, so
  remote streams must go through a local proxy.
- `internal/player/local/player.go`: call `stageNext` after any change to the queue, position or
  repeat mode, so the engine always holds the right next track. New sources plug in with
  `AddSource(prefix, resolver)`, which turns a track into a playable URI.
- `internal/player/local/crossfade.go`: runs two engines and swaps them at each crossfade; callbacks of
  the engine that is not current are ignored. The fades themselves run inside the engine, by stream
  position. Settings must reach both engines: extend `configure` when adding one.
- `internal/player/local/exclusive.go`, `card_linux.go`, `card_windows.go`: `:exclusive`. On Linux it reserves the card over D-Bus
  (`org.freedesktop.ReserveDevice1`), then the engine uses `alsasink` on `hw:`. Only one engine can hold the
  card, so nothing may stage a crossfade meanwhile. PipeWire's volume no longer applies: a card without its own
  volume control must be turned down before it opens. Never test this on a card the user is listening to.
- Windows: `scripts/windows/runtime.sh` prepares the GStreamer that the download carries, pinned in `packages.lock`.
  Output goes through our own `volume` element before `wasapi2sink`, which has no volume in exclusive mode and would
  play at full level. `wasapi2sink` also falls back to shared mode silently, so `exclusive_windows.go` asks WASAPI first.
  A new plugin must be added to the script's list. Files and updates are replaced as a set (`updater/folder.go`).
- `internal/loudness` (BS.1770 meter), `gst/measure.go` (decodes a file for it) and
  `local/leveler.go` (background queue, cached in `multistreamer/loudness.json`). File tags win over measurements.
- `internal/spectrum`: FFT and bar levels. The engine taps samples after the filter and picks those at
  the pipeline clock's current time, because decoding runs ahead of what is heard.
- `internal/lyrics`: LRCLIB client. Word timings come only from its `lyricsfile` field (YAML). When the exact
  match has none, another upload of the same length is used.
- `internal/tui/bigtext`: large text as images (Kitty graphics protocol with Unicode placeholders, so the
  images live in ordinary cells and Bubble Tea can repaint them). Fonts come from `fc-match`; do not scan
  the font folders, that took 24 s here. `views/lyrics_big.go` sends an image only when its look changes,
  and `tui/lyrics_panel.go` runs the frames and estimates the position between player updates.
- `internal/tui/`: `model.go` is the root model; panels are in `views/`.

## Rules

- Keep the copyright lines in `LICENSE` and `NOTICE`: the MIT license requires them. Nowhere else needs the old name.
- The program was renamed on 2026-12-31 (module `github.com/sailoukik/MultiStreamer`, binary `multistreamer`), so
  changes from the original project no longer merge cleanly. Port them by hand.
- The updater, `scripts/install.sh`, `scripts/install.ps1` (plain ASCII, runs in PowerShell 5.1) and `.goreleaser.yml` must point at `sailoukik/MultiStreamer`.
- To release: set `internal/version/version.go`, add a dated `CHANGELOG.md` section, merge, then push the tag `vX.Y.Z`.
  The Windows zip is named `x64`, not `amd64`, or updaters up to 2.8.1 would break their install. `release.yml` tries the archives on four Linux systems and Windows before publishing; there is no macOS download.
- Releases must be numbered above the previous one, or the updater ignores them.
- `gh` commands: pass `--repo sailoukik/MultiStreamer` when opening pull requests, because `gh`
  can target the parent repository of a fork.
- Never commit tokens, keys or music files.
- Small atomic commits with conventional prefixes (`feat:`, `fix:`, `docs:`, `ci:`).
