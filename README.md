# MultiStreamer

One terminal music player for your local lossless library and your streaming services.

[![CI](https://github.com/sailoukik/MultiStreamer/actions/workflows/ci.yml/badge.svg)](https://github.com/sailoukik/MultiStreamer/actions/workflows/ci.yml)
[![License: MIT](https://img.shields.io/badge/license-MIT-blue.svg)](LICENSE)

MultiStreamer is a fork of [vibez](https://github.com/simonepelosi/vibez) by Simone Pelosi.
vibez is an Apple Music and local file player. This fork aims to put every source in one
library, queue and search, and to play each one at the best quality it offers.

## Status

Early development, based on vibez 2.6.1. Added so far, on Linux:

- Navidrome and Subsonic servers, in the same search and queue as local files.
- YouTube Music without an account, in the same search and queue as local files.
- Gapless playback, also between local and streamed tracks.
- ReplayGain: `:replaygain track`, `:replaygain album` or `:replaygain off` (the default). Local files
  without tags are measured in the background (EBU R128, -18 LUFS). A file you start before it has
  been measured plays at its original level that time.
- Crossfade: `:crossfade 5` for five seconds, `:crossfade off` for gapless (the default). Consecutive
  tracks of an album always stay gapless.
- Spectrum visualizer in Now Playing: `:spectrum` turns it on or off.
- Apple Music and your own files in one search, library and queue: `./vibez --hybrid --music-dir ~/Music`.
  Songs you own as lossless files play from disk. Not yet tried with a real account.
- Working shuffle: every track plays once per pass.
- Bit depth and sample rate in Now Playing, such as `FLAC 24/96`.
- Large lyrics that light up word by word, like in Apple Music: press `y`, and click any word to jump there.
  Large type needs Kitty or Ghostty. Songs without word timings light up line by line.
- Exclusive output, like WASAPI Exclusive in MusicBee: `:exclusive on` plays straight to your DAC at each file's
  own sample rate, and Now Playing shows what the DAC really runs at. Linux only, not with Apple Music.

With ReplayGain and crossfade off, a flat equalizer and full volume, the player does not alter your samples.
PipeWire may still resample them if your device runs at a different rate; `:exclusive on` avoids that.
While it is on, no other program can use the DAC, crossfade rests, and the system volume keys do not work: use
vibez's volume, where 100% leaves the samples unaltered. `:exclusive off` gives the DAC back.

| Source | Status |
|---|---|
| Local files (FLAC, ALAC, WAV, MP3, Opus and more) | Works |
| Apple Music | Works, inherited from vibez; needs a subscription and an Apple developer token |
| Navidrome / Subsonic | Works on Linux; streams your original files, never transcoded |
| YouTube Music | Works on Linux without an account; about 130 kbps Opus; needs yt-dlp |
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
./vibez auth subsonic login           # connect to your Navidrome or Subsonic server once
./vibez --subsonic                    # your server, plus local files if a music folder is set
./vibez --youtube                     # YouTube Music, plus local files if a music folder is set
./vibez --demo                        # try the interface with fake data
```

`--youtube` needs a recent [yt-dlp](https://github.com/yt-dlp/yt-dlp) and a JavaScript runtime for it, such as
Deno. If songs are refused, update yt-dlp first. To use a copy that is not on your `PATH`, set `yt_dlp_path` in
`~/.config/vibez/config.json`. Songs are streamed, not saved. YouTube does not offer or approve this kind of access,
and its terms restrict it, so whether to use it is your decision.

The binary, Go module and config directory (`~/.config/vibez`) keep the vibez name for now, so
that upstream fixes merge cleanly. The inherited features, key bindings and settings are
described in the [vibez README](docs/VIBEZ.md).

## Credits and license

MIT licensed. The original work is copyright Simone Pelosi; see [LICENSE](LICENSE).
Third-party notices are in [NOTICE](NOTICE). If you like the player, consider
[supporting vibez](https://ko-fi.com/pelpsi).
