# Installs the latest lid release on Windows:
#   irm https://raw.githubusercontent.com/neoighodaro/lid/main/install.ps1 | iex
# $env:LID_INSTALL_DIR picks where it goes (default %LOCALAPPDATA%\Programs\lid);
# $env:LID_VERSION pins a tag.
& {
    $ErrorActionPreference = 'Stop'
    $ProgressPreference = 'SilentlyContinue'
    [Net.ServicePointManager]::SecurityProtocol = [Net.ServicePointManager]::SecurityProtocol -bor [Net.SecurityProtocolType]::Tls12

    $repo = 'neoighodaro/lid'
    $dir = $env:LID_INSTALL_DIR
    if (-not $dir) { $dir = Join-Path $env:LOCALAPPDATA 'Programs\lid' }

    $version = $env:LID_VERSION
    if (-not $version) {
        $version = (Invoke-RestMethod -UseBasicParsing "https://api.github.com/repos/$repo/releases/latest").tag_name
    }
    if (-not $version) { throw 'lid: cannot find the latest release' }

    if ($env:PROCESSOR_ARCHITECTURE -eq 'ARM64' -or $env:PROCESSOR_ARCHITEW6432 -eq 'ARM64') {
        Write-Host 'note: this is the Intel/AMD build of lid. It runs on Windows on ARM, but Docker Sandboxes needs an Intel or AMD PC to start a sandbox.'
    }

    $asset = "lid-$version-windows-amd64.zip"
    $base = "https://github.com/$repo/releases/download/$version"
    $tmp = Join-Path ([IO.Path]::GetTempPath()) ("lid-install-" + [Guid]::NewGuid().ToString('N'))
    New-Item -ItemType Directory -Path $tmp | Out-Null

    try {
        Write-Host "downloading lid $version for windows/amd64"
        $zip = Join-Path $tmp $asset
        $sums = Join-Path $tmp 'checksums.txt'
        Invoke-WebRequest -UseBasicParsing -Uri "$base/$asset" -OutFile $zip
        Invoke-WebRequest -UseBasicParsing -Uri "$base/checksums.txt" -OutFile $sums

        $want = $null
        foreach ($line in Get-Content $sums) {
            $fields = $line -split '\s+', 2
            if ($fields.Count -eq 2 -and $fields[1].Trim().TrimStart('*') -eq $asset) { $want = $fields[0] }
        }
        $got = (Get-FileHash -Algorithm SHA256 -Path $zip).Hash
        if (-not $want -or $want -ine $got) { throw "lid: checksum mismatch for $asset" }

        Expand-Archive -Path $zip -DestinationPath $tmp -Force
        $new = Join-Path $tmp 'lid.exe'
        if (-not (Test-Path $new)) { throw "lid: $asset holds no lid.exe" }

        New-Item -ItemType Directory -Path $dir -Force | Out-Null
        $target = Join-Path $dir 'lid.exe'
        if (Test-Path $target) {
            $old = "$target.old"
            if (Test-Path $old) { Remove-Item $old -Force -ErrorAction SilentlyContinue }
            if (Test-Path $old) { Move-Item $old "$old.$([DateTime]::UtcNow.Ticks)" -Force }
            Move-Item $target $old -Force
        }
        Move-Item $new $target -Force
    }
    finally {
        Remove-Item $tmp -Recurse -Force -ErrorAction SilentlyContinue
    }

    Write-Host "installed $(& $target --version) to $target"

    $userPath = [Environment]::GetEnvironmentVariable('Path', 'User')
    $entries = @()
    if ($userPath) { $entries = @($userPath -split ';' | Where-Object { $_ }) }
    if ($entries -notcontains $dir) {
        [Environment]::SetEnvironmentVariable('Path', (($entries + $dir) -join ';'), 'User')
        $env:Path = "$env:Path;$dir"
        Write-Host "added $dir to your Path; open a new terminal for other windows to see it"
    }
}
