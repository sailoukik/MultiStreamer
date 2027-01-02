# Changelog

Notable changes to MultiStreamer. The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.0.0/).

## [Unreleased]

## [2.9.0] — 2027-01-02

### Added
- Windows now has the features of the Linux version: YouTube Music, Navidrome and Subsonic, gapless playback, crossfade,
  ReplayGain with loudness measurement, the spectrum, and OGG and AIFF files. It uses the same sound engine, which
  comes with the download.
- `:exclusive on` on Windows plays straight to your DAC at each file's own sample rate. It has not been tried on
  real hardware yet, so start with a low volume.
- Media keys and the Windows volume panel control local playback, not only Apple Music.
- `multistreamer doctor` checks the sound engine, your sound devices and yt-dlp.

### Changed
- The Windows download holds several files, and updates replace all of them together. **Coming from 2.8.1 or older on
  Windows, run the [install command](https://github.com/sailoukik/MultiStreamer/blob/main/docs/INSTALL.md#windows) once
  more**, because those versions cannot update to this one by themselves.

### Fixed
- Pressing `+` or `-` before playing anything on a fresh install no longer drops the volume from 100% to 5% or 0%.

## [2.8.1] — 2027-01-02

### Added
- A Windows installer: one line in PowerShell downloads and checks MultiStreamer and adds it to the Start menu. See
  [INSTALL.md](https://github.com/sailoukik/MultiStreamer/blob/main/docs/INSTALL.md#windows).

### Changed
- When `--local` asks for your music folder, Enter picks your Music folder, and a folder that does not exist is asked
  for again instead of being saved.

### Fixed
- Volume with local files, YouTube Music and Navidrome on Linux. It always showed 0%, so `+` set it to 5% and `-` muted it.
- `l` moves to the next band in the equalizer instead of opening the library.
- The start screen says that `?` shows the keys.

## [2.8.0] — 2027-01-02

### Added
- Separate searches: with several sources, a search starts in your own files, and `ctrl+s` switches to YouTube
  Music (or another source) or to everywhere.
- Artist and album search for local files. `ctrl+f` limits any search to songs, albums, artists or playlists.
- A tidy music folder. `:organize` shows how your files would be sorted into `Artist/Album` folders, `:organize on`
  sorts them and every file you add later, and `:organize undo` puts all of them back. It is off until you turn it on,
  never overwrites or deletes a file, and keeps file names. Not in Apple Music mode yet.
- A `HI-RES` badge on local files with 24 bits or more, and the sample rate and bit rate of every local file.
- A cheatsheet: press `?`, or see the README.
- `F5` (or `:refresh`) finds files added to or removed from the music folder, without a restart.

### Changed
- `?` opens the cheatsheet. The About page is now at `:about`.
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
