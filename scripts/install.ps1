# MultiStreamer installer for Windows 10 and 11 - https://github.com/sailoukik/MultiStreamer
#
# Paste this into PowerShell (no administrator rights needed):
#   irm https://raw.githubusercontent.com/sailoukik/MultiStreamer/main/scripts/install.ps1 | iex
#
# To install from files you already downloaded, put multistreamer_windows_amd64.zip and
# checksums.txt in one folder and set this first:
#   $env:MULTISTREAMER_FROM = "D:\MultiStreamer"
#
# Keep this file plain ASCII: Windows PowerShell 5.1 misreads anything else.

function Install-MultiStreamer {
    $ErrorActionPreference = 'Stop'
    $ProgressPreference = 'SilentlyContinue' # the progress bar makes downloads in PowerShell 5.1 very slow
    [Net.ServicePointManager]::SecurityProtocol = [Net.ServicePointManager]::SecurityProtocol -bor [Net.SecurityProtocolType]::Tls12

    $zipName = 'multistreamer_windows_amd64.zip'
    $dir = Join-Path $env:LOCALAPPDATA 'Programs\MultiStreamer'
    $exe = Join-Path $dir 'multistreamer.exe'
    $tmp = Join-Path ([IO.Path]::GetTempPath()) ('multistreamer-' + [Guid]::NewGuid())

    if (-not [Environment]::Is64BitOperatingSystem) { throw 'MultiStreamer needs 64-bit Windows.' }
    if (Get-Process multistreamer -ErrorAction SilentlyContinue) { throw 'MultiStreamer is running. Quit it with :q, then run this again.' }

    New-Item -ItemType Directory -Force $tmp | Out-Null
    try {
        if ($env:MULTISTREAMER_FROM) {
            Write-Host "Using the files in $env:MULTISTREAMER_FROM"
            foreach ($f in $zipName, 'checksums.txt') { Copy-Item (Join-Path $env:MULTISTREAMER_FROM $f) $tmp }
        } else {
            Write-Host 'Downloading MultiStreamer...'
            $url = 'https://github.com/sailoukik/MultiStreamer/releases/latest/download'
            foreach ($f in $zipName, 'checksums.txt') { Invoke-WebRequest "$url/$f" -OutFile (Join-Path $tmp $f) -UseBasicParsing }
        }
        $zip = Join-Path $tmp $zipName

        $want = ''
        foreach ($line in Get-Content (Join-Path $tmp 'checksums.txt')) {
            $hash, $name = $line -split '\s+', 2
            if ($name -and $name.TrimStart('*') -eq $zipName) { $want = $hash }
        }
        if (-not $want) { throw "checksums.txt does not list $zipName. Nothing was installed." }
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
}

Install-MultiStreamer
