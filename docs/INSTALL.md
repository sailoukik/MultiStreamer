# Install MultiStreamer

Downloads exist for 64-bit Linux and Windows on Intel and AMD processors. After installing, follow the
[tutorial](TUTORIAL.md).

| | Linux | Windows |
|---|---|---|
| Your own music files | FLAC, ALAC and AAC (M4A), WAV, AIFF, MP3, OGG | The same |
| YouTube Music, Navidrome / Subsonic | Yes | Yes |
| Lyrics, equalizer, themes, media keys | Yes | Yes |
| Crossfade, ReplayGain, spectrum, exclusive output | Yes | Yes |
| Large lyrics | In Kitty or Ghostty | Normal size |
| Apple Music | With your own [developer token](#apple-music) | With your own [developer token](#apple-music) |

## Linux

**1. Install GStreamer**, which decodes and plays the music.

Arch:

```sh
sudo pacman -Syu --needed gst-plugins-base gst-plugins-good gst-libav
```

Ubuntu 24.04, Debian 13 or newer:

```sh
sudo apt install gstreamer1.0-plugins-base gstreamer1.0-plugins-good gstreamer1.0-libav gstreamer1.0-alsa gstreamer1.0-pulseaudio
```

Fedora:

```sh
sudo dnf install gstreamer1-plugins-base gstreamer1-plugins-good gstreamer1-plugin-libav
```

**2. Install MultiStreamer.** This downloads the latest release, checks it and puts it in `~/.local/bin`. You can
[read the script](../scripts/install.sh) first.

```sh
curl --proto '=https' --tlsv1.2 -sSf https://raw.githubusercontent.com/sailoukik/MultiStreamer/main/scripts/install.sh | sh
```

**3. Open a new terminal** and check it:

```sh
multistreamer version
```

**4. Only for YouTube Music:** install a recent [yt-dlp](https://github.com/yt-dlp/yt-dlp/wiki/Installation) and
[Deno](https://docs.deno.com/runtime/getting_started/installation/), which yt-dlp needs for YouTube.

## Windows

Use Windows 10 or 11 with [Windows Terminal](https://aka.ms/terminal), which Windows 11 already includes.

**1. Open PowerShell** (press the Windows key, type `powershell`, press Enter) and paste this:

```powershell
irm https://raw.githubusercontent.com/sailoukik/MultiStreamer/main/scripts/install.ps1 | iex
```

The [script](../scripts/install.ps1) downloads the latest version, checks it, and adds a Start menu entry. It installs for
your user only, so it needs no administrator rights.

**2. Open MultiStreamer** from the Start menu, or type this in a terminal:

```powershell
multistreamer --local
```

The first start asks where your music is. Press Enter to use your Music folder.

**3. For YouTube Music** (optional), install yt-dlp, open a new terminal and start MultiStreamer with `--youtube`:

```powershell
winget install yt-dlp.yt-dlp
multistreamer --youtube
```

`:exclusive on` plays straight to your DAC at each file's own sample rate. The Windows volume does not apply then, so
MultiStreamer starts at 20%. To name a device, use part of its name, as in `:exclusive JA11`.

If something does not work, `multistreamer doctor` checks the sound engine, your sound devices and yt-dlp.

### Without the script

Download `multistreamer_windows_x64.zip` from the
[latest release](https://github.com/sailoukik/MultiStreamer/releases/latest), extract all of it (the program needs the files beside it), open a terminal in that folder
and run `.\multistreamer.exe --local`. The program is not code-signed, so Windows SmartScreen may warn about it. You can
[check your download](#check-a-download) before choosing **More info → Run anyway**.

### Remove it

```powershell
Remove-Item -Recurse "$env:LOCALAPPDATA\Programs\MultiStreamer"
Remove-Item "$([Environment]::GetFolderPath('Programs'))\MultiStreamer.lnk"
```

Your settings stay in `%APPDATA%\multistreamer`; delete that folder too if you don't want them.

## Update

- **Linux:** run the install command again.
- **Windows:** close MultiStreamer and run the PowerShell command again. Versions from 2.9.0 also update themselves.

Your settings are kept.

## Remove

- **Linux:** `rm ~/.local/bin/multistreamer`. Settings are in `~/.config/multistreamer`, caches in `~/.cache/multistreamer`.
- **Windows:** delete `%LOCALAPPDATA%\Programs\MultiStreamer`. Settings are in `%APPDATA%\multistreamer`.

## Apple Music

Apple only lets programs in with a developer token, and the downloads do not contain one. To use Apple Music you
need a subscription and a paid Apple Developer account to make a token. Put it in `config.json` as
`apple_developer_token`, then run `multistreamer auth login`.

## Check a download

Each release has a `checksums.txt`; the Linux installer checks it for you. For a file you downloaded by hand:

```sh
sha256sum -c --ignore-missing checksums.txt
```

```powershell
# Windows: prints True when the file is intact
$h = (Get-FileHash multistreamer_windows_x64.zip -Algorithm SHA256).Hash.ToLower()
(Select-String -Path checksums.txt -SimpleMatch multistreamer_windows_x64.zip).Line.StartsWith($h)
```

To check that a file was built from this repository, use the [GitHub CLI](https://cli.github.com/):

```sh
gh attestation verify multistreamer_linux_amd64.tar.gz --repo sailoukik/MultiStreamer
```

## Build it yourself

You need Linux, Go 1.26 or newer, a C/C++ compiler and the GStreamer development files. macOS has no download, but local
files play there in a build of your own.

```sh
git clone https://github.com/sailoukik/MultiStreamer
cd MultiStreamer
make build
./multistreamer --demo
```

The Windows version is built on Linux too, with [MinGW-w64](https://www.mingw-w64.org/):

```sh
scripts/windows/runtime.sh build/windows    # GStreamer for Windows, from pinned packages
export PKG_CONFIG_LIBDIR=$PWD/build/windows/sdk/lib/pkgconfig
export GOOS=windows CGO_ENABLED=1 CC=x86_64-w64-mingw32-gcc CXX=x86_64-w64-mingw32-g++
go build -o build/windows/runtime/multistreamer.exe .
```

The folder `build/windows/runtime` then holds everything to copy to the Windows computer.

[CONTRIBUTING.md](../CONTRIBUTING.md) has the details.
