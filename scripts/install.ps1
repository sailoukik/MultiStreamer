# MultiStreamer installer for Windows 10 and 11 - https://github.com/sailoukik/MultiStreamer
#
# Paste this into PowerShell (no administrator rights needed):
#   irm https://raw.githubusercontent.com/sailoukik/MultiStreamer/main/scripts/install.ps1 | iex
#
# To install from files you already downloaded, put multistreamer_windows_x64.zip and
# checksums.txt in one folder and set this first:
#   $env:MULTISTREAMER_FROM = "D:\MultiStreamer"
#
# Keep this file plain ASCII: Windows PowerShell 5.1 misreads anything else.

function Install-MultiStreamer {
    $ErrorActionPreference = 'Stop'
    $ProgressPreference = 'SilentlyContinue' # the progress bar makes downloads in PowerShell 5.1 very slow
    [Net.ServicePointManager]::SecurityProtocol = [Net.ServicePointManager]::SecurityProtocol -bor [Net.SecurityProtocolType]::Tls12

    $dir = Join-Path $env:LOCALAPPDATA 'Programs\MultiStreamer'
    $exe = Join-Path $dir 'multistreamer.exe'
    $tmp = Join-Path ([IO.Path]::GetTempPath()) ('multistreamer-' + [Guid]::NewGuid())

    if (-not [Environment]::Is64BitOperatingSystem) { throw 'MultiStreamer needs 64-bit Windows.' }
    if (Get-Process multistreamer -ErrorAction SilentlyContinue) { throw 'MultiStreamer is running. Quit it with :q, then run this again.' }

    New-Item -ItemType Directory -Force $tmp | Out-Null
    try {
        if ($env:MULTISTREAMER_FROM) {
            Write-Host "Using the files in $env:MULTISTREAMER_FROM"
            Copy-Item (Join-Path $env:MULTISTREAMER_FROM 'checksums.txt') $tmp
        } else {
            Write-Host 'Downloading MultiStreamer...'
            $url = 'https://github.com/sailoukik/MultiStreamer/releases/latest/download'
            Invoke-WebRequest "$url/checksums.txt" -OutFile (Join-Path $tmp 'checksums.txt') -UseBasicParsing
        }

        # Releases up to 2.8.1 use the name ending in amd64.
        $sums = @{}
        foreach ($line in Get-Content (Join-Path $tmp 'checksums.txt')) {
            $hash, $name = $line -split '\s+', 2
            if ($name) { $sums[$name.TrimStart('*')] = $hash }
        }
        $zipName = @('multistreamer_windows_x64.zip', 'multistreamer_windows_amd64.zip' | Where-Object { $sums[$_] })[0]
        if (-not $zipName) { throw 'checksums.txt does not list a Windows download. Nothing was installed.' }
        $want = $sums[$zipName]
        $zip = Join-Path $tmp $zipName
        if ($env:MULTISTREAMER_FROM) { Copy-Item (Join-Path $env:MULTISTREAMER_FROM $zipName) $zip }
        else { Invoke-WebRequest "$url/$zipName" -OutFile $zip -UseBasicParsing }
        if ((Get-FileHash $zip -Algorithm SHA256).Hash -ne $want) { throw 'The download is damaged. Nothing was installed, so try again.' }

        New-Item -ItemType Directory -Force $dir | Out-Null
        Expand-Archive -Force $zip $dir
    } finally {
        Remove-Item -Recurse -Force $tmp -ErrorAction SilentlyContinue
    }

    # Not "| Select-Object -First 1": that can end the program early, with exit code -1.
    $version = @(& $exe version)[0]
    if ($LASTEXITCODE -ne 0) { throw "multistreamer.exe did not start (code $LASTEXITCODE)." }

    # For this window and for new ones.
    $path = [Environment]::GetEnvironmentVariable('Path', 'User')
    if (@($path -split ';') -notcontains $dir) {
        [Environment]::SetEnvironmentVariable('Path', (@($path, $dir) -ne '' -join ';'), 'User')
    }
    if (@($env:Path -split ';') -notcontains $dir) { $env:Path += ";$dir" }

    # Start menu entry that plays the music folder, in Windows Terminal if there is one.
    $link = (New-Object -ComObject WScript.Shell).CreateShortcut((Join-Path ([Environment]::GetFolderPath('Programs')) 'MultiStreamer.lnk'))
    $wt = Join-Path $env:LOCALAPPDATA 'Microsoft\WindowsApps\wt.exe'
    if (Test-Path $wt) {
        $link.TargetPath = $wt
        $link.Arguments = "`"$exe`" --local"
    } else {
        $link.TargetPath = $exe
        $link.Arguments = '--local'
    }
    $link.WorkingDirectory = $env:USERPROFILE
    $link.Description = 'Terminal music player'
    $link.Save()

    Write-Host ''
    Write-Host "$version is installed." -ForegroundColor Green
    Write-Host 'Open MultiStreamer from the Start menu, or type: multistreamer --local'
    Write-Host 'For YouTube Music as well: winget install yt-dlp.yt-dlp, then in a new window: multistreamer --youtube'
}

Install-MultiStreamer
