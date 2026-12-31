# Changelog

Notable changes to MultiStreamer. The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.0.0/).

## [Unreleased]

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
- New logo, an electric guitar, and an orange default theme. In custom themes, the `bear` color is now `guitar`.
- The program is now called MultiStreamer everywhere: the command is `multistreamer`, settings are in
  `~/.config/multistreamer`, and environment variables start with `MULTISTREAMER_`.
