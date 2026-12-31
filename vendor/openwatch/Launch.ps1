# Windows PowerShell 5.1 or later. Settings contain no passwords.
Set-StrictMode -Version 3.0
$ErrorActionPreference = 'Stop'
$root = $PSScriptRoot
$exe = $null
foreach ($dir in @($root, (Join-Path $root 'build'))) {
    foreach ($name in @('OpenWatchServer.exe', 'openwatch.exe')) {
        $path = Join-Path $dir $name
        if (Test-Path -LiteralPath $path -PathType Leaf) { $exe = $path; break }
    }
    if ($exe) { break }
}
if (-not $exe) { $exe = Join-Path $root 'OpenWatchServer.exe' }
$dll = Join-Path (Split-Path -Parent $exe) 'openwatch.dll'
$runDir = Join-Path $root 'run'
$settingsFile = Join-Path $runDir 'launcher.json'
$hostFile = Join-Path $runDir 'host.json'

function Save-Json($Path, $Value) {
    $temporary = $Path + '.' + [guid]::NewGuid().ToString('N') + '.tmp'
    try {
        [IO.File]::WriteAllText($temporary, ($Value | ConvertTo-Json -Depth 5), [Text.UTF8Encoding]::new($false))
        Move-Item -LiteralPath $temporary -Destination $Path -Force
    } finally {
        if (Test-Path -LiteralPath $temporary) { Remove-Item -LiteralPath $temporary }
    }
}

function Read-Setting([string]$Key, [string]$Prompt, [switch]$Optional) {
    $previous = [string]$settings[$Key]
    $hint = if ($previous) { ' [' + $previous + ']' } else { '' }
    $answer = (Read-Host ($Prompt + $hint)).Trim().Trim('"')
    if (-not $answer) { $answer = $previous }
    if (-not $Optional -and -not $answer) { throw "$Prompt is required" }
    if ($answer -match '[\r\n\x00]') { throw "$Prompt contains a control character" }
    $settings[$Key] = $answer
    return $answer
}

function Find-Game {
    $candidate = [string]$settings['Game']
    if (-not $candidate) {
        $remembered = Join-Path $root 'local/game_path.txt'
        if (Test-Path -LiteralPath $remembered -PathType Leaf) {
            $candidate = [IO.File]::ReadAllText($remembered).Trim()
        }
    }
    while ($true) {
        if ($candidate -and (Test-Path -LiteralPath $candidate -PathType Container)) {
            $searchDir = Join-Path $candidate '_retail_'
            if (-not (Test-Path -LiteralPath $searchDir -PathType Container)) { $searchDir = $candidate }
            $found = Get-ChildItem -LiteralPath $searchDir -Filter '*.exe' -File -ErrorAction SilentlyContinue |
                Where-Object { $_.Length -gt 10MB -and $_.Name -notlike 'OpenWatch*' } |
                Sort-Object Length -Descending |
                Select-Object -First 1
            if ($found) { $candidate = $found.FullName }
        }
        if ($candidate -and (Test-Path -LiteralPath $candidate -PathType Leaf)) {
            $settings['Game'] = (Get-Item -LiteralPath $candidate).FullName
            return [string]$settings['Game']
        }
        $candidate = (Read-Host 'Path to your compatible game client executable').Trim().Trim('"')
        if (-not $candidate) { throw 'A valid game path is required' }
    }
}

function Invoke-OpenWatch([string[]]$Arguments) {
    & $exe @Arguments
    if ($LASTEXITCODE -ne 0) { throw "OpenWatch exited with code $LASTEXITCODE; see logs/" }
}

function Read-Accounts {
    $ErrorActionPreference = 'Continue'
    $lines = @(& $exe account list 2>&1)
    if ($LASTEXITCODE -ne 0) { return $null }
    try {
        $rows = ($lines | Out-String) | ConvertFrom-Json -ErrorAction Stop
        return @{ Rows = @($rows | Where-Object { $null -ne $_ }) }
    } catch { return $null }
}

function Native-Argument([string]$Value) {
    $escaped = [regex]::Replace($Value, '(\\*)"', '$1$1\"')
    $escaped = [regex]::Replace($escaped, '(\\+)$', '$1$1')
    return '"' + $escaped + '"'
}

function Managed-Host {
    if (-not (Test-Path -LiteralPath $hostFile -PathType Leaf)) { return $null }
    $record = [IO.File]::ReadAllText($hostFile) | ConvertFrom-Json
    $process = Get-Process -Id ([int]$record.pid) -ErrorAction SilentlyContinue
    if ($null -eq $process) { return $null }
    if ($process.StartTime.ToUniversalTime().Ticks.ToString() -ne [string]$record.started) { return $null }
    if (-not [string]::Equals($process.Path, $exe, [StringComparison]::OrdinalIgnoreCase)) {
        throw 'The recorded host process has a different executable; it will not be stopped or reused'
    }
    $voice = if ($record.PSObject.Properties['voice']) { [string]$record.voice } else { '' }
    return @{ Process = $process; Arguments = [string]$record.arguments; Voice = $voice }
}

function Wait-Host($Process) {
    $timer = [Diagnostics.Stopwatch]::StartNew()
    while ($timer.Elapsed.TotalSeconds -lt 120) {
        $Process.Refresh()
        if ($Process.HasExited) {
            $failure = Get-Content -LiteralPath (Join-Path $root 'logs/host.stderr.log') -Tail 12 -ErrorAction SilentlyContinue
            throw ("The host exited with code " + $Process.ExitCode + ":`n" + ($failure -join "`n"))
        }
        # The host process watches a server process of the same executable, and that one holds the ports.
        $listeners = @(Get-NetTCPConnection -State Listen -LocalPort 13724, 13726 -ErrorAction SilentlyContinue | Where-Object {
            [string]::Equals((Get-Process -Id $_.OwningProcess -ErrorAction SilentlyContinue).Path, $exe, [StringComparison]::OrdinalIgnoreCase)
        })
        $ports = @($listeners | Select-Object -ExpandProperty LocalPort)
        if ($ports -contains 13724 -and $ports -contains 13726 -and $null -ne (Read-Accounts)) { return }
        Start-Sleep -Milliseconds 500
    }
    throw 'The host has not become ready in 120 seconds; see logs/host.stdout.log and logs/host.stderr.log'
}

function Read-RamLimit {
    $gb = [math]::Round((Get-CimInstance Win32_ComputerSystem).TotalPhysicalMemory / 1GB)
    $ram = Read-Setting 'MaxRam' "Server RAM limit in GB, 2 or more, 0 for automatic (this PC has $gb GB)" -Optional
    if ($ram -and ($ram -notmatch '^\d{1,4}$' -or ([int]$ram -ne 0 -and [int]$ram -lt 2))) {
        throw "Server RAM limit '$ram': use a whole number of GB, 2 or more, or 0 for automatic"
    }
    if ($ram -and [int]$ram -gt $gb) {
        Write-Host "Warning: this PC has only $gb GB, so $ram GB will not hold the server back. It can run this PC out of memory." -ForegroundColor Yellow
    }
    if ($ram -and [int]$ram -ne 0) { return @('--max-ram', $ram) }
    return @()
}

# The voice settings of this folder's server (local\voice.json, docs/GUIDE.md "Voice chat"). The launcher writes only
# its own default, the built-in voice server on 40 media ports (20 players in a party and a team room, 13 in a match
# room too). A file
# the host wrote by hand is left as it is; one the host turns off is kept beside it as voice.json.off.
$voiceFile = Join-Path $root 'local/voice.json'
$voiceOff = $voiceFile + '.off'
$voiceDefault = '{"provider": "builtin", "media_ports": [3850, 3889]}'

function Read-Voice {
    if (-not $settings['Voice']) { $settings['Voice'] = 'Y' }
    $answer = Read-Setting 'Voice' 'Voice chat for your players, Y or N'
    if ($answer -match '^(y|yes)$') { $settings['Voice'] = 'Y'; return $true }
    if ($answer -match '^(n|no)$') { $settings['Voice'] = 'N'; return $false }
    throw "Voice chat '$answer': answer Y or N"
}

function Set-Voice([bool]$On) {
    if ($On) {
        if (Test-Path -LiteralPath $voiceFile -PathType Leaf) { return }
        New-Item -ItemType Directory -Path (Split-Path -Parent $voiceFile) -Force | Out-Null
        if (Test-Path -LiteralPath $voiceOff -PathType Leaf) {
            Move-Item -LiteralPath $voiceOff -Destination $voiceFile
        } else {
            [IO.File]::WriteAllText($voiceFile, $voiceDefault + "`n", [Text.UTF8Encoding]::new($false))
        }
    } elseif (Test-Path -LiteralPath $voiceFile -PathType Leaf) {
        if (Test-Path -LiteralPath $voiceOff) { throw "local\voice.json.off is there already: move it or local\voice.json away first" }
        Move-Item -LiteralPath $voiceFile -Destination $voiceOff
    }
}

# The ports of the voice server the file names, for the forwarding line (the server's defaults where it names none):
# 'external' for an external voice provider, $null for a file that does not read (the server says why when it starts).
function Voice-Ports {
    $tcp = @(5222, 13729); $udp = @(3850, 4105)
    try {
        $config = [IO.File]::ReadAllText($voiceFile) | ConvertFrom-Json
        if ($null -eq $config) { return $null }
        if ($config.PSObject.Properties['provider'] -and [string]$config.provider -ne 'builtin') { return 'external' }
        if (-not $config.PSObject.Properties['provider'] -and $config.PSObject.Properties['server']) { return 'external' }
        if ($config.PSObject.Properties['xmpp_port'] -and [int]$config.xmpp_port) { $tcp[0] = [int]$config.xmpp_port }
        if ($config.PSObject.Properties['http_port'] -and [int]$config.http_port) { $tcp[1] = [int]$config.http_port }
        if ($config.PSObject.Properties['media_ports'] -and @($config.media_ports).Count -eq 2 -and [int]$config.media_ports[0]) {
            $udp = @([int]$config.media_ports[0], [int]$config.media_ports[1])
        } elseif (-not ($config.PSObject.Properties['public_host'] -and [string]$config.public_host)) {
            $udp[1] = $udp[0] + 39 # with neither media_ports nor public_host the server takes the first 40 ports
        }
    } catch { return $null }
    return "TCP $($tcp[0]), TCP $($tcp[1]) and UDP $($udp[0])-$($udp[1])"
}

function Start-Host([string]$Game) {
    $account = Read-Setting 'HostAccount' 'Your host account name'
    $advertise = Read-Setting 'Advertise' 'IPv4 or DNS address your friend can reach'
    $source = Read-Setting 'SourceURL' 'HTTP(S) URL offering this server source'
    $guest = Read-Setting 'GuestAccount' 'Friend account to create if missing (blank to skip)' -Optional
    $ramLimit = @(Read-RamLimit)
    $voice = Read-Voice
    Save-Json $settingsFile $settings
    $arguments = @('host', '--bind', '0.0.0.0', '--source-url', $source,
        '--game', $Game, '--account', $account) + $ramLimit
    $argumentLine = ($arguments | ForEach-Object { Native-Argument $_ }) -join ' '
    $hostState = Managed-Host
    if ($null -ne $hostState -and ($hostState.Arguments -ne $argumentLine -or ($hostState.Voice -ne $settings['Voice'] -and ($hostState.Voice -or $settings['Voice'] -eq 'N')))) {
        throw 'A host from this folder is still running with other settings. Stop its launcher window before changing them'
    }
    if ($null -eq $hostState) {
        Set-Voice $voice
        New-Item -ItemType Directory -Path (Join-Path $root 'logs') -Force | Out-Null
        $server = Start-Process -FilePath $exe -ArgumentList $argumentLine -WorkingDirectory $root -WindowStyle Hidden `
            -RedirectStandardOutput (Join-Path $root 'logs/host.stdout.log') `
            -RedirectStandardError (Join-Path $root 'logs/host.stderr.log') -PassThru
        $hostState = @{ Process = $server; Arguments = $argumentLine }
        Save-Json $hostFile @{ pid = $server.Id; started = $server.StartTime.ToUniversalTime().Ticks.ToString(); arguments = $argumentLine; voice = $settings['Voice'] }
    } else {
        Write-Host 'Reusing the host already started from this folder.'
    }
    Wait-Host $hostState.Process
    if ($guest) {
        $accounts = Read-Accounts
        if ($null -eq $accounts) { throw 'The local account service cannot be read' }
        $existing = @($accounts.Rows | Where-Object { $_.name -ieq $guest })
        if ($existing.Count -eq 0) {
            Write-Host 'Set the password your friend will type on their PC. It is not saved by this script.'
            Invoke-OpenWatch -Arguments @('account', 'create', $guest)
        } elseif ($existing[0].banned) {
            throw "Account $guest is banned; no account or password was changed"
        } else {
            Write-Host "Keeping the existing password of $guest."
        }
    }
    Write-Host "Your friend joins: ${advertise}:13726"
    Write-Host 'Forward TCP 13724, TCP 13726 and UDP 13730 to this PC. Keep the port numbers unchanged.'
    if (Test-Path -LiteralPath $voiceFile -PathType Leaf) {
        $voicePorts = Voice-Ports
        if ($voicePorts -eq 'external') {
            Write-Host 'Voice chat is on, through the external voice provider in local\voice.json.'
        } elseif ($voicePorts) {
            Write-Host "Voice chat is on: also forward $voicePorts to this PC. Each player turns voice on in the game (Options, Sound)."
        } else {
            Write-Warning 'local\voice.json does not read: the server log says why, and voice chat stays off until it is fixed.'
        }
    } else {
        Write-Host 'Voice chat is off. Start this host again and answer Y to turn it on.'
    }
    Write-Host 'The host game uses the local server directly; router hairpin NAT is not needed for it.'
    Invoke-OpenWatch -Arguments @('play', '--no-server', '--game', $Game, '--account', $account, '--dll', $dll)
    Write-Host 'Your game ended. The server stays available to your friend until you press Enter.'
    Read-Host 'Press Enter to stop this host' | Out-Null
    $current = Managed-Host
    if ($null -ne $current -and $current.Process.Id -eq $hostState.Process.Id) {
        Stop-Process -Id $current.Process.Id
        Remove-Item -LiteralPath $hostFile
    }
}

function Join-Host([string]$Game) {
    $server = Read-Setting 'Server' 'Server address (IPv4 or DNS, optionally :13726)'
    $account = Read-Setting 'JoinAccount' 'Account name created by your host'
    Save-Json $settingsFile $settings
    # This folder's own server default would take the place of the joined server's voice settings: set it aside (a
    # host start with Y puts it back). A file the player wrote is kept, as it is meant for every server.
    if ((Test-Path -LiteralPath $voiceFile -PathType Leaf) -and -not (Test-Path -LiteralPath $voiceOff) -and
        [IO.File]::ReadAllText($voiceFile).Trim() -eq $voiceDefault) {
        Move-Item -LiteralPath $voiceFile -Destination $voiceOff
        Write-Host 'Your own server''s voice settings are set aside as local\voice.json.off, so this game takes the voice chat of the server it joins.'
    }
    Invoke-OpenWatch -Arguments @('join', $server, '--account', $account, '--game', $Game, '--dll', $dll)
}

$lock = $null
Push-Location $root
try {
    foreach ($required in @($exe, $dll, (Join-Path $root 'data/schemas_174.json'))) {
        if (-not (Test-Path -LiteralPath $required -PathType Leaf)) { throw "Required file missing: $required. Extract the complete bundle first" }
    }
    New-Item -ItemType Directory -Path $runDir -Force | Out-Null
    try {
        $lock = [IO.File]::Open((Join-Path $runDir 'launcher.lock'), [IO.FileMode]::OpenOrCreate, [IO.FileAccess]::ReadWrite, [IO.FileShare]::None)
    } catch { throw 'This folder already has a launcher window open. Use that window; another game was not started' }
    $settings = [ordered]@{ Game = ''; HostAccount = ''; Advertise = ''; SourceURL = ''; GuestAccount = ''; MaxRam = ''; Voice = ''; Server = ''; JoinAccount = '' }
    if (Test-Path -LiteralPath $settingsFile -PathType Leaf) {
        $saved = [IO.File]::ReadAllText($settingsFile) | ConvertFrom-Json
        foreach ($property in $saved.PSObject.Properties) {
            if ($settings.Contains($property.Name)) { $settings[$property.Name] = [string]$property.Value }
        }
    }
    Write-Host 'OpenWatch Launcher'
    Write-Host 'Copyright (C) 2026 OpenWatch Team | OpenWatch Snapshot License v1.0 (LicenseRef-OpenWatch-Snapshot-1.0; NO WARRANTY)'
    Write-Host 'Independent community project | Not affiliated with Blizzard Entertainment, Inc.'
    Write-Host '1. Host and play'
    Write-Host '2. Join and play'
    $choice = Read-Host 'Choose 1 or 2'
    if ($choice -notin @('1', '2')) { throw 'Choose 1 or 2' }
    $game = Find-Game
    $gameProcName = [System.IO.Path]::GetFileNameWithoutExtension($game)
    foreach ($running in @(Get-Process -Name $gameProcName -ErrorAction SilentlyContinue)) {
        if ([string]::Equals($running.Path, $game, [StringComparison]::OrdinalIgnoreCase)) {
            throw 'This game is already running. It was left untouched; close it before starting another session'
        }
    }
    if ($choice -eq '1') { Start-Host $game } else { Join-Host $game }
} catch {
    Write-Host ("Error: " + $_.Exception.Message) -ForegroundColor Red
    exit 1
} finally {
    if ($null -ne $lock) { $lock.Dispose() }
    Pop-Location
}
