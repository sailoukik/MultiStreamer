# Tutorial

Ten minutes from the first start to playing your music with lyrics. [Install MultiStreamer](INSTALL.md) first.

## 1. Look around with fake music

```sh
multistreamer --demo
```

This needs no files and no account, and makes no sound. MultiStreamer is driven by the keyboard, and the bottom line
always shows the keys that work right now. Press `l` for the library, `q` for the queue, and `:q` then Enter to quit.

## 2. Play your own files

Name your music folder once. On Linux:

```sh
multistreamer --local --music-dir ~/Music
```

On Windows:

```powershell
multistreamer --local --music-dir "$env:USERPROFILE\Music"
```

The folder is saved, so from now on `multistreamer --local` is enough. The first start reads all your files and
takes longer with a large library.

1. Press `l`, choose **Songs**, **Albums** or **Artists** with `↑` `↓`, and press Enter.
2. Press Enter on a song to play it, or Tab to add it to the queue.
3. Press `P` to play the whole list you are looking at.

Added new files to the folder? Press F5 and they show up, without a restart. Songs with 24 bits or more have a `HI-RES`
badge, and every song shows its format, such as `FLAC 24/96 · 2903 kbps`.

Is the folder a mess? Type `:organize` to see how its files would be sorted into `Artist/Album` folders. `:organize on`
does it, and sorts every file you add later. `:organize undo` puts them all back.

Forgot a key? Press `?` for the cheatsheet.

## 3. Search

Press `/` and type. Then:

- Enter plays the result now.
- Tab adds it to the end of the queue.
- Shift+Tab plays it next.
- Esc closes the search and keeps your results.
- Ctrl+F shows only songs, albums, artists or playlists. Press Enter on an artist to see their albums.
- Ctrl+S chooses where to search, if you have more than one source: your own files, YouTube Music, or everywhere.

## 4. Control the music

| Key | Does |
|---|---|
| Space | Play or pause |
| `n` / `p` | Next or previous song |
| `←` / `→` | Back or forward 10 seconds |
| `+` / `-` | Volume |
| `s` / `r` | Shuffle / repeat |
| `q` | Show the queue: `J` and `K` move a song, `d` removes it |
| `e` | Equalizer: `←` `→` choose a band, `↑` `↓` change it, `r` resets |

Media keys work too.

## 5. Sing along

Press `y`. The lyrics follow the song, word by word when timings exist for it. Click a line, or a word, to jump
there. In the Kitty and Ghostty terminals the lyrics are shown in large type. They come from
[LRCLIB](https://lrclib.net), so some songs have none.

## 6. YouTube Music

With yt-dlp and Deno installed (see [Linux](INSTALL.md#linux) or [Windows](INSTALL.md#windows)):

```sh
multistreamer --youtube
```

No account is needed. Songs from YouTube Music and your own folder share one search and one queue. If songs are
refused, update yt-dlp first. YouTube does not offer or approve this kind of access and its terms restrict it, so
whether to use it is your decision.

## 7. Your own server

For [Navidrome](https://www.navidrome.org/) or another Subsonic server, log in once, then start:

```sh
multistreamer auth subsonic login
multistreamer --subsonic
```

You can combine the sources: `multistreamer --youtube --subsonic`.

## 8. Better sound

Press `:`, type a command and press Enter. MultiStreamer remembers each setting.

| Command | Does |
|---|---|
| `:replaygain track` | Plays all songs equally loud; `album` keeps the differences within an album |
| `:crossfade 5` | Blends songs over 5 seconds; `off` goes back to gapless |
| `:spectrum` | Shows or hides moving bars |
| `:exclusive on` | Sends each file straight to your DAC at its own sample rate; other programs stay silent meanwhile |

## 9. Make it yours

- `:art` shows the album cover in Now Playing.
- Themes: set `"theme"` to `default` (orange), `dracula`, `gruvbox` or `nord` in `config.json`, then restart. The file
  is in `~/.config/multistreamer` on Linux and `%APPDATA%\multistreamer` on Windows.

## If something goes wrong

| Problem | Try |
|---|---|
| `multistreamer` is not found | Open a new terminal |
| Linux: an error about `libgst…` | Install the GStreamer packages from the [install page](INSTALL.md#linux) |
| No sound | Check that the volume is not 0 with `:vol`, and that your system uses the right output |
| Strange symbols | Use a font with symbols, such as [JetBrains Mono Nerd Font](https://www.nerdfonts.com/) |
| Is something missing? | `multistreamer doctor` checks the sound engine, the sound devices on Windows, and yt-dlp |
| Anything else | `:debug-logs` shows what happened; [open an issue](https://github.com/sailoukik/MultiStreamer/issues) with it |

The [guide](GUIDE.md) lists every key, command and setting.
