# MultiStreamer

<img src="assets/logo.png" width="140" alt="MultiStreamer logo: an orange electric guitar">

One terminal music player for your local lossless library and your streaming services.

[![CI](https://github.com/sailoukik/MultiStreamer/actions/workflows/ci.yml/badge.svg)](https://github.com/sailoukik/MultiStreamer/actions/workflows/ci.yml)
[![License: MIT](https://img.shields.io/badge/license-MIT-blue.svg)](LICENSE)

Local files, Apple Music, Navidrome and YouTube Music share one library, queue and search, and each
source plays at the best quality it offers. Made by [Sai Loukik](https://github.com/sailoukik).

## Install

**Linux:** install [GStreamer](docs/INSTALL.md#linux), then run

```sh
curl --proto '=https' --tlsv1.2 -sSf https://raw.githubusercontent.com/sailoukik/MultiStreamer/main/scripts/install.sh | sh
```

**Windows:** paste this into PowerShell, then open MultiStreamer from the Start menu:

```powershell
irm https://raw.githubusercontent.com/sailoukik/MultiStreamer/main/scripts/install.ps1 | iex
```

Or take the zip from the [latest release](https://github.com/sailoukik/MultiStreamer/releases/latest).

Then play your music:

```sh
multistreamer --local --music-dir ~/Music
```

New here? The [tutorial](docs/TUTORIAL.md) takes ten minutes. The [guide](docs/GUIDE.md) lists every key, command and
setting. To build it yourself, see the [install page](docs/INSTALL.md#build-it-yourself).

## Cheatsheet

Press `?` in MultiStreamer to see this list.

| Play | |
|---|---|
| `Space` | Play or pause |
| `n` / `p` | Next or previous song |
| `←` / `→` | Back or forward 10 seconds |
| `+` / `-` | Volume |
| `s` / `r` | Shuffle / repeat |
| `f` / `x` | Love / suggest less |

| Open | |
|---|---|
| `/` | Search |
| `l` | Library |
| `q` | Queue |
| `y` | Lyrics |
| `e` | Equalizer |
| `?` | This cheatsheet |
| `Esc` | Back or close |
| `:q` | Quit |

| Search and library | |
|---|---|
| `Enter` | Play, or open an artist or album |
| `Tab` | Add to the queue |
| `Shift+Tab` | Play next |
| `Ctrl+S` | Search: your files, YouTube Music or everywhere |
| `Ctrl+F` | Search: only songs, albums, artists or playlists |
| `P` | Library: play the whole list |

| Queue | |
|---|---|
| `Enter` | Play from here |
| `J` / `K` | Move the song down or up |
| `d` / `c` | Remove the song / clear the queue |

| Your music folder | |
|---|---|
| `F5` | Find new and removed files |
| `:organize` | Preview sorting into Artist/Album folders |
| `:organize on` | Sort it now, and new files as they arrive |
| `:organize off` | Stop sorting new files |
| `:organize undo` | Put every moved file back |

| Sound | |
|---|---|
| `:exclusive on` | Play straight to the DAC (Linux) |
| `:crossfade 5` | Fade between songs for 5 seconds (Linux) |
| `:replaygain track` | Play songs equally loud (Linux) |
| `:spectrum` | Spectrum visualizer (Linux) |

The [guide](docs/GUIDE.md#key-bindings) lists the rest.

## Status

Early development. Windows plays local files, with lyrics and the equalizer. On Linux it also has:

- Navidrome and Subsonic servers, in the same search and queue as local files.
- YouTube Music without an account, in the same search and queue as local files.
- Gapless playback, also between local and streamed tracks.
- ReplayGain: `:replaygain track`, `:replaygain album` or `:replaygain off` (the default). Local files
  without tags are measured in the background (EBU R128, -18 LUFS). A file you start before it has
  been measured plays at its original level that time.
- Crossfade: `:crossfade 5` for five seconds, `:crossfade off` for gapless (the default). Consecutive
  tracks of an album always stay gapless.
- Spectrum visualizer in Now Playing: `:spectrum` turns it on or off.
- Apple Music and your own files in one search, library and queue: `multistreamer --hybrid --music-dir ~/Music`.
  Songs you own as lossless files play from disk. Not yet tried with a real account.
- Working shuffle: every track plays once per pass.
- A `HI-RES` badge on local files with 24 bits or more, and every file's format, such as `FLAC 24/96 · 2903 kbps`.
- A tidy music folder: `:organize` shows how your files would be sorted into `Artist/Album` folders, `:organize on` does
  it and keeps doing it for new files, and `:organize undo` puts them all back.
- Large lyrics that light up word by word, like in Apple Music: press `y`, and click any word to jump there.
  Large type needs Kitty or Ghostty. Songs without word timings light up line by line.
- Exclusive output, like WASAPI Exclusive in MusicBee: `:exclusive on` plays straight to your DAC at each file's
  own sample rate, and Now Playing shows what the DAC really runs at. Linux only, not with Apple Music.

With ReplayGain and crossfade off, a flat equalizer and full volume, the player does not alter your samples.
PipeWire may still resample them if your device runs at a different rate; `:exclusive on` avoids that.
While it is on, no other program can use the DAC, crossfade rests, and the system volume keys do not work: use
MultiStreamer's volume, where 100% leaves the samples unaltered. `:exclusive off` gives the DAC back.

| Source | Status |
|---|---|
| Local files (FLAC, ALAC, WAV, MP3 and more) | Works |
| Apple Music | Works; needs a subscription and an Apple developer token |
| Navidrome / Subsonic | Works on Linux; streams your original files, never transcoded |
| YouTube Music | Works on Linux without an account; about 130 kbps Opus; needs yt-dlp |
| Spotify | Planned |

See [ROADMAP.md](ROADMAP.md) for the order of work.

## License

MIT, see [LICENSE](LICENSE). Copyright notices for the code MultiStreamer builds on are in [NOTICE](NOTICE).
