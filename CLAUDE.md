# MultiStreamer

Terminal music player in Go (Bubble Tea v2 + GStreamer through cgo). Fork of
`simonepelosi/vibez` (MIT). Goal: local lossless files and streaming services in one TUI, each
at the best quality its source offers. Linux is the main target; CI also covers macOS and Windows.

## Status

Done: M0 (foundation), M1 (local playback quality), M2 (one library, many sources).
Next: **M3 (Navidrome / Subsonic)**. Plan: `ROADMAP.md`.
Update this section and the roadmap when a milestone is finished.

## Commands

```sh
make build                                   # builds ./vibez
go test ./...                                # all tests
go test ./internal/player/... -count=1       # audio engine only
go vet ./... && golangci-lint run            # CI pins golangci-lint v2.11.4
./vibez --demo                               # interface with fake data
VIBEZ_NULL_AUDIO=1 ./vibez --local --music-dir DIR   # no sound output
```

- vibez keeps its config in `$HOME/.config/vibez` and ignores `XDG_CONFIG_HOME`. For trial runs set
  `HOME` to a scratch directory, or the run overwrites the real settings.
- Tests that decode AAC fail without `gst-libav` (or another GStreamer AAC decoder).
- If you change `XDG_CACHE_HOME` for tests, GStreamer rescans its plugins on first use, which
  takes over a minute. Reuse that cache directory, or set `GST_REGISTRY`.

## Architecture

- `cmd/root.go`: flags and startup. Separate paths for `--local`, `--demo` and Apple Music
  (`browserless_flow.go`).
- `internal/provider/provider.go`: `Provider` interface (search, library, playlists) and `Track`.
  Implementations: `apple`, `local`, `demo`.
- `internal/provider/multi`: combines sources and routes each ID to its owner by prefix. IDs are
  never rewritten, so a new source needs its own prefix (`local:` and `local-album:` are taken).
  A failing source becomes a warning while any other works. Used by `--local`; add sources there.
- `internal/player/player.go`: `Player` interface (transport, queue, EQ). Implementations:
  `browserless` (Apple Music), `local`, `demo`.
- `internal/player/gst/player.go`: Linux GStreamer pipeline, mostly C in the cgo preamble.
  `SetNextURI` + `OnStreamStart` give gapless changes. ReplayGain runs in the audio filter, in
  32-bit float; with it off, samples pass through unchanged. `output_test.go` checks the exact
  output samples, so extend it when touching the filter chain.
  It only accepts `file://` and loopback `http://` URIs, and disables remote HTTP sources, so
  remote streams must go through a local proxy.
- `internal/player/local/player.go`: call `stageNext` after any change to the queue, position or
  repeat mode, so the engine always holds the right next track. New sources plug in with
  `AddSource(prefix, resolver)`, which turns a track into a playable URI (Linux only so far).
- `internal/tui/`: `model.go` is the root model; panels are in `views/`.

## Rules

- Keep `LICENSE`, `NOTICE` and the credit to vibez.
- Keep the module path `github.com/simone-vibes/vibez` and the `vibez` binary name, so upstream
  merges stay easy (`git fetch upstream && git merge upstream/main`).
- The updater, `scripts/install.sh` and `.goreleaser.yml` must point at `sailoukik/MultiStreamer`,
  never at upstream. Check this after every upstream merge.
- Fork releases must be numbered above `internal/version/version.go`, or the updater ignores them.
- `gh` commands: pass `--repo sailoukik/MultiStreamer` when opening pull requests, because `gh`
  can target the parent repository of a fork.
- Never commit tokens, keys or music files.
- Small atomic commits with conventional prefixes (`feat:`, `fix:`, `docs:`, `ci:`).
