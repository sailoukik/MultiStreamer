# MultiStreamer

One terminal music player for your local lossless library and your streaming services.

[![CI](https://github.com/sailoukik/MultiStreamer/actions/workflows/ci.yml/badge.svg)](https://github.com/sailoukik/MultiStreamer/actions/workflows/ci.yml)
[![License: MIT](https://img.shields.io/badge/license-MIT-blue.svg)](LICENSE)

MultiStreamer is a fork of [vibez](https://github.com/simonepelosi/vibez) by Simone Pelosi.
vibez is an Apple Music and local file player. This fork aims to put every source in one
library, queue and search, and to play each one at the best quality it offers.

## Status

Early development, based on vibez 2.6.1. Added so far, for local files on Linux:

- Gapless playback.
- ReplayGain from file tags: `:replaygain track`, `:replaygain album` or `:replaygain off` (the default).
- Working shuffle: every track plays once per pass.
- Bit depth and sample rate in Now Playing, such as `FLAC 24/96`.

With ReplayGain off, a flat equalizer and full volume, the player does not alter your samples.
PipeWire may still resample them if your device runs at a different rate.

| Source | Status |
|---|---|
| Local files (FLAC, ALAC, WAV, MP3, Opus and more) | Works |
| Apple Music | Works, inherited from vibez; needs a subscription and an Apple developer token |
| Navidrome / Subsonic | Planned |
| Spotify | Planned |

See [ROADMAP.md](ROADMAP.md) for the order of work.

## Build and run (Linux)

You need Go, a C/C++ compiler, `pkg-config`, GStreamer with the base and good plugins, and an
AAC decoder. On Arch:

```sh
sudo pacman -Syu --needed go gcc pkgconf gstreamer gst-plugins-base gst-plugins-good gst-libav
```

Then:

```sh
git clone https://github.com/sailoukik/MultiStreamer
cd MultiStreamer
make build
./vibez --local --music-dir ~/Music   # your own files
./vibez --demo                        # try the interface with fake data
```

The binary, Go module and config directory (`~/.config/vibez`) keep the vibez name for now, so
that upstream fixes merge cleanly. The inherited features, key bindings and settings are
described in the [vibez README](docs/VIBEZ.md).

## Credits and license

MIT licensed. The original work is copyright Simone Pelosi; see [LICENSE](LICENSE).
Third-party notices are in [NOTICE](NOTICE). If you like the player, consider
[supporting vibez](https://ko-fi.com/pelpsi).
