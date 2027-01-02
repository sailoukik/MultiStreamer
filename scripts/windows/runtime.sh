#!/usr/bin/env bash
# Builds what the Windows version needs besides its own code, on Linux:
#
#   scripts/windows/runtime.sh DIR
#
#   DIR/sdk       headers and import libraries to compile against
#   DIR/runtime   libraries, GStreamer plugins and licences that ship with the program
#
# GStreamer comes from MSYS2, pinned in packages.lock. FFmpeg is built here with only
# its AAC and ALAC decoders: the packaged one is GPL and brings dozens of video libraries.
#
# Needs curl, zstd, make and MinGW (x86_64-w64-mingw32-gcc). To compile afterwards:
#   export PKG_CONFIG_LIBDIR=DIR/sdk/lib/pkgconfig CC=x86_64-w64-mingw32-gcc CXX=x86_64-w64-mingw32-g++
#   CGO_ENABLED=1 GOOS=windows go build
set -euo pipefail

ffmpeg=9.1
ffmpeg_sha=1a4d394ae63d190a526cd052eb4415c156b5c5e2df37efab41a7de0b8fde2433
# What plays the supported files and streams. A name that is missing stops the script.
plugins="coreelements playback typefindfunctions app audioconvert audioresample volume equalizer
  flac mpg123 isomp4 wavparse aiff audioparsers id3demux apetag ogg vorbis opus matroska soup wasapi2 libav"

here=$(cd "$(dirname "$0")" && pwd)
mkdir -p "${1:?usage: runtime.sh DIR}"
out=$(cd "$1" && pwd)
work=$out/work
host=x86_64-w64-mingw32
mkdir -p "$work/dl" "$work/root"

# Packages
packages=$(sed -n 's/^[0-9a-f]\{64\}  //p' "$here/packages.lock")
cd "$work/dl"
for p in $packages; do
  [ -f "$p" ] || echo "https://repo.msys2.org/mingw/ucrt64/$p"
done | xargs -r -P 6 -I{} curl -sSfLO --retry 5 --retry-all-errors {}
grep -v '^#' "$here/packages.lock" | sha256sum --check --quiet
for p in $packages; do
  zstd -dcq "$p" | tar -x -C "$work/root" ucrt64
done
root=$work/root/ucrt64

# FFmpeg
if [ ! -f "$work/ffmpeg/bin/avcodec-63.dll" ]; then
  curl -sSfLO --retry 5 --retry-all-errors "https://ffmpeg.org/releases/ffmpeg-$ffmpeg.tar.xz"
  echo "$ffmpeg_sha  ffmpeg-$ffmpeg.tar.xz" | sha256sum --check --quiet
  tar -xJf "ffmpeg-$ffmpeg.tar.xz" -C "$work"
  mkdir -p "$work/ffmpeg-build"
  cd "$work/ffmpeg-build"
  "../ffmpeg-$ffmpeg/configure" --prefix="$work/ffmpeg" \
    --target-os=mingw32 --arch=x86_64 --enable-cross-compile --cross-prefix=$host- --pkg-config=false \
    --disable-everything --disable-autodetect --disable-programs --disable-doc --disable-network --disable-debug \
    --disable-x86asm --disable-avdevice --disable-swscale --enable-shared --disable-static \
    --enable-decoder=aac,aac_latm,alac --enable-parser=aac,aac_latm --extra-ldflags=-static-libgcc > configure.log
  make -j"$(nproc)" install > make.log 2>&1 || { tail -30 make.log; exit 1; }
  cp "../ffmpeg-$ffmpeg/COPYING.LGPLv2.1" "$work/ffmpeg/" # CI keeps only this folder
fi

# What compiling needs
rm -rf "$out/sdk" "$out/runtime"
mkdir -p "$out/sdk/lib/glib-2.0" "$out/runtime/gstreamer-1.0" "$out/runtime/licenses"
cp -r "$root/include" "$out/sdk/"
cp -r "$root/lib/pkgconfig" "$root"/lib/*.dll.a "$out/sdk/lib/"
cp -r "$root/lib/glib-2.0/include" "$out/sdk/lib/glib-2.0/"
# shellcheck disable=SC2016 # pkg-config fills in pcfiledir
sed -i 's|^prefix=.*|prefix=${pcfiledir}/../..|' "$out"/sdk/lib/pkgconfig/*.pc

# What ships: the plugins, and every library they load
cd "$out/runtime"
for p in $plugins; do
  cp "$root/lib/gstreamer-1.0/libgst$p.dll" gstreamer-1.0/
done
windows=" advapi32 avrt bcrypt dnsapi iphlpapi kernel32 mmdevapi msvcrt ole32 shell32 shlwapi user32 ws2_32 "
while :; do
  added=
  for dll in $(find . -name '*.dll' -exec $host-objdump -p {} + | sed -n 's/^\tDLL Name: //p' | sort -u); do
    lower=$(echo "${dll%.*}" | tr '[:upper:]' '[:lower:]')
    case "$lower" in api-ms-win-*) continue ;; esac
    if [[ "$windows" == *" $lower "* || -f "$dll" ]]; then continue; fi
    if [ -f "$work/ffmpeg/bin/$dll" ]; then
      cp "$work/ffmpeg/bin/$dll" .
    elif [ -f "$root/bin/$dll" ]; then
      cp "$root/bin/$dll" .
    else
      echo "runtime.sh: $dll is needed but not in packages.lock" >&2
      exit 1
    fi
    added=1
  done
  [ -n "$added" ] || break
done
find . -name '*.dll' -exec $host-strip --strip-unneeded {} +

# Licences
cp -r "$root"/share/licenses/* licenses/
mkdir -p licenses/ffmpeg
cp "$work/ffmpeg/COPYING.LGPLv2.1" licenses/ffmpeg/
{
  echo "MultiStreamer plays music with GStreamer and the libraries in this folder. They are"
  echo "separate works under their own licences, mostly the LGPL 2.1 or later (see"
  echo "ffmpeg/COPYING.LGPLv2.1 for its text). You may replace any of them with your own build."
  echo
  echo "FFmpeg $ffmpeg, LGPL 2.1 or later, AAC and ALAC decoders only:"
  echo "  source https://ffmpeg.org/releases/ffmpeg-$ffmpeg.tar.xz"
  echo "  built by https://github.com/sailoukik/MultiStreamer/blob/main/scripts/windows/runtime.sh"
  echo
  echo "The others are unmodified MSYS2 packages. Their sources are at"
  echo "https://repo.msys2.org/mingw/sources/ and https://github.com/msys2/MINGW-packages:"
  for p in $packages; do
    licence=$(zstd -dcq "$work/dl/$p" | tar -xO .PKGINFO | sed -n 's/^license = //p' | sed 's/^spdx://' | paste -sd ';')
    echo "  ${p%-any.pkg.tar.zst}: $licence"
  done
} > licenses/README.txt
echo "runtime: $(du -sh . | cut -f1), $(find . -name '*.dll' | wc -l) libraries"
