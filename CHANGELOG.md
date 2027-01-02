# Changelog

Notable changes to MultiStreamer. The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.0.0/).

## [Unreleased]

### Added
- Separate searches: with several sources, a search starts in your own files, and `ctrl+s` switches to YouTube
  Music (or another source) or to everywhere.
- Artist and album search for local files. `ctrl+f` limits any search to songs, albums, artists or playlists.
- `F5` (or `:refresh`) finds files added to or removed from the music folder, without a restart.

### Changed
- Albums with the same title by different artists are no longer mixed in local search, and album artist tags keep
  songs with guests on their album.
- The first start after updating reads the tags of all local files again.

## [2.7.0] — 2026-12-31

The first MultiStreamer release, for Linux and Windows. [Install it](https://github.com/sailoukik/MultiStreamer/blob/main/docs/INSTALL.md),
then follow the [tutorial](https://github.com/sailoukik/MultiStreamer/blob/main/docs/TUTORIAL.md).

On Windows it plays local files, with lyrics, the equalizer and themes. The sources and sound features below need
Linux for now. Apple Music needs your own developer token.

### Added
- Gapless playback, ReplayGain and a bit depth and sample rate readout for local files.
- One library, queue and search for several sources.
- Navidrome and Subsonic servers (`--subsonic`).
- Spectrum visualizer (`:spectrum`).
- Crossfade (`:crossfade`) and loudness measurement for files without tags.
- Apple Music and local files together (`--hybrid`).
- YouTube Music without an account (`--youtube`).
- Exclusive output to a DAC at each track's own sample rate (`:exclusive`).
- Large, word-synced, clickable lyrics (`y`).

### Changed
- Without Apple Music set up, a plain `multistreamer` plays your own files and asks for the music folder the first time.
- New logo, an electric guitar, and an orange default theme. In custom themes, the `bear` color is now `guitar`.
- The program is now called MultiStreamer everywhere: the command is `multistreamer`, settings are in
  `~/.config/multistreamer`, and environment variables start with `MULTISTREAMER_`.
