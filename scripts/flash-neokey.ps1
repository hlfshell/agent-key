#Requires -Version 5.1

[CmdletBinding()]
param([string]$FirmwareDirectory)

$ErrorActionPreference = 'Stop'

$RuntimeName = 'adafruit-circuitpython-adafruit_neokey_trinkey_m0-en_US-10.3.2.uf2'
$RuntimeHash = '0617ADF1168C9C57CA14EF9CD7EA9D18D9C2DF3643AC62BC3EF5F4C0CF8BCAA9'
$BoardId = 'adafruit_neokey_trinkey_m0'
$FirmwareFiles = 'boot.py', 'key_lights.py', 'code.py'

function Get-NeoKey {
    $keys = @(Get-PnpDevice -PresentOnly |
        Where-Object InstanceId -Match '^USB\\VID_239A&PID_(00FF|80FF|8100)\\')
    if ($keys.Count -gt 1) {
        throw 'More than one NeoKey is connected. Unplug the others and run this script again.'
    }
    if ($keys.Count -eq 1) { return $keys[0] }
}

function Wait-NeoKey([bool]$Connected) {
    $deadline = (Get-Date).AddSeconds(30)
    do {
        $key = Get-NeoKey
        if ($Connected -and $null -ne $key) { return $key }
        if (-not $Connected -and $null -eq $key) { return }
        Start-Sleep -Milliseconds 350
    } while ((Get-Date) -lt $deadline)
    if ($Connected) {
        throw 'No NeoKey detected. Seat it firmly in a USB port or a known-good USB data adapter and try again.'
    }
    throw 'The NeoKey is still connected. Unplug it before continuing.'
}

function Find-Drive([string]$Label) {
    $volumes = @(Get-Volume -FileSystemLabel $Label -ErrorAction SilentlyContinue |
        Where-Object DriveLetter)
    if ($volumes.Count -gt 1) {
        throw "Multiple $Label drives found. Disconnect the other boards and run this script again."
    }
    if ($volumes.Count -eq 1) { return "$($volumes[0].DriveLetter):\" }
}

function Wait-Drive([string]$Label, [string]$IdentityFile) {
    $deadline = (Get-Date).AddSeconds(45)
    do {
        $drive = Find-Drive $Label
        if ($drive -and (Test-Path -LiteralPath (Join-Path $drive $IdentityFile) -PathType Leaf)) {
            return $drive
        }
        Start-Sleep -Milliseconds 350
    } while ((Get-Date) -lt $deadline)
    throw "$Label did not appear with $IdentityFile. Check the LED and USB connection, then try again."
}

function Get-Runtime([string]$Drive) {
    $info = Get-Content -LiteralPath (Join-Path $Drive 'boot_out.txt') -Raw
    if ($info -notmatch "(?m)^Board ID:[ 	]*$BoardId[ 	]*\r?$") {
        throw "$Drive is not the expected NeoKey CIRCUITPY volume."
    }
    return $info
}

function Confirm-Runtime([string]$Drive) {
    $info = Get-Runtime $Drive
    if ($info -notmatch '(?m)^Adafruit CircuitPython 10\.3\.2\b') {
        throw 'CircuitPython did not report the expected 10.3.2 runtime.'
    }
    $key = Get-NeoKey
    if (-not $key -or $key.InstanceId -notmatch '^USB\\VID_239A&PID_8100\\') {
        throw 'The NeoKey did not enumerate in CircuitPython mode.'
    }
}

function Confirm-Scripts([string]$Drive, [hashtable]$Expected) {
    foreach ($name in $FirmwareFiles) {
        $written = Get-FileHash -Algorithm SHA256 -LiteralPath (Join-Path $Drive $name)
        if ($written.Hash -ne $Expected[$name]) {
            throw "Verification failed for $name on $Drive."
        }
    }
}

function Confirm-Handshake {
    if (Get-Process -Name agentkey -ErrorAction SilentlyContinue) {
        Write-Warning 'The helper may own the port. Skipped direct serial test. Run agentkey.exe doctor and check for Connected.'
        return
    }
    $ports = @(Get-PnpDevice -PresentOnly | Where-Object {
        $_.InstanceId -match '^USB\\VID_239A&PID_8100[&\\]' -and $_.Class -eq 'Ports'
    })
    if ($ports.Count -ne 1 -or $ports[0].FriendlyName -notmatch '\((COM\d+)\)') {
        throw 'Expected one NeoKey serial port. Check Device Manager and reconnect without pressing reset.'
    }
    $serial = [System.IO.Ports.SerialPort]::new($Matches[1], 115200)
    try {
        $serial.DtrEnable = $true
        $serial.WriteTimeout = 500
        $serial.Open()
        $serial.DiscardInBuffer()
        $reply = ''
        for ($attempt = 0; $attempt -lt 8; $attempt++) {
            $serial.WriteLine('AK1 hello')
            Start-Sleep -Milliseconds 250
            $reply += $serial.ReadExisting()
            if ($reply.Contains("AK1 ready`nAK1 dashboard`nAK1 rgb`n")) { break }
        }
        if ($attempt -eq 8) { throw 'The files match but the NeoKey did not complete the RGB handshake.' }
        foreach ($command in ('AK1 idle', 'AK1 rgb 030946 pulse 3000')) {
            $serial.WriteLine($command)
            Start-Sleep -Milliseconds 250
            if (-not $serial.ReadExisting().Contains("AK1 alive`n")) {
                throw "NeoKey did not acknowledge $command."
            }
        }
        Write-Host 'PASS: NeoKey answered the handshake and acknowledged named and RGB commands.'
    } finally {
        $serial.Dispose()
    }
}

function Request-Yes([string]$Prompt) {
    return (Read-Host "$Prompt [y/N]") -match '^\s*y(?:es)?\s*$'
}

$key = Get-NeoKey
if (-not $key) {
    [void](Read-Host 'Plug in one Adafruit NeoKey Trinkey M0, then press Enter')
    $key = Wait-NeoKey $true
}
Write-Host "Detected $($key.FriendlyName) ($($key.InstanceId.Split('\')[1]))."

if (-not (Request-Yes 'Flash CircuitPython and install the agent-key scripts?')) {
    Write-Host 'Flash skipped.'
    return
}

if (-not $FirmwareDirectory) {
    $FirmwareDirectory = $PSScriptRoot
    $restore = Join-Path $PSScriptRoot 'restore'
    if (Test-Path -LiteralPath $restore -PathType Container) {
        $FirmwareDirectory = $restore
    } elseif (-not (Test-Path -LiteralPath (Join-Path $PSScriptRoot 'boot.py') -PathType Leaf)) {
        $FirmwareDirectory = Join-Path (Split-Path -Parent $PSScriptRoot) 'firmware'
    }
}
$expected = @{}
foreach ($name in $FirmwareFiles) {
    $expected[$name] = (Get-FileHash -Algorithm SHA256 -LiteralPath (Join-Path $FirmwareDirectory $name)).Hash
}
$image = Join-Path $FirmwareDirectory $RuntimeName
if (-not (Test-Path -LiteralPath $image -PathType Leaf)) {
    $image = Join-Path (Join-Path $FirmwareDirectory 'runtime') $RuntimeName
}
if (-not (Test-Path -LiteralPath $image -PathType Leaf)) {
    # A source checkout omits the UF2. Never put an unverified download on the key.
    $url = "https://downloads.circuitpython.org/bin/$BoardId/en_US/$RuntimeName"
    $download = [System.IO.Path]::GetTempFileName()
    try {
        Write-Host 'Downloading the pinned CircuitPython runtime...'
        Invoke-WebRequest -UseBasicParsing -Uri $url -OutFile $download -TimeoutSec 45
        if ((Get-FileHash -Algorithm SHA256 -LiteralPath $download).Hash -ne $RuntimeHash) {
            throw 'Downloaded NeoKey runtime does not match the pinned checksum.'
        }
        [void][System.IO.Directory]::CreateDirectory((Split-Path -Parent $image))
        Move-Item -LiteralPath $download -Destination $image
    } finally {
        if (Test-Path -LiteralPath $download) { Remove-Item -LiteralPath $download }
    }
}
if ((Get-FileHash -Algorithm SHA256 -LiteralPath $image).Hash -ne $RuntimeHash) {
    throw "The UF2 checksum for $image does not match. Use the UF2 from the agent-key release."
}

$backup = Join-Path $env:LOCALAPPDATA ('AgentKey\firmware-backups\' + (Get-Date -Format 'yyyyMMdd-HHmmssfff'))
[void](New-Item -ItemType Directory -Path $backup)
$runtimeDrive = Find-Drive 'CIRCUITPY'
if ($runtimeDrive) {
    [void](Get-Runtime $runtimeDrive)
    foreach ($name in ($FirmwareFiles + 'main.py')) {
        $old = Join-Path $runtimeDrive $name
        if (Test-Path -LiteralPath $old -PathType Leaf) {
            Copy-Item -LiteralPath $old -Destination $backup
        }
    }
}

if (-not (Find-Drive 'TRINKEYBOOT')) {
    Write-Host 'If CIRCUITPY is open, close its files. Quickly press the tiny RESET button twice.'
    Write-Host 'The NeoPixel should turn green and a new drive named TRINKEYBOOT should appear.'
}
$bootDrive = Wait-Drive 'TRINKEYBOOT' 'INFO_UF2.TXT'
$key = Get-NeoKey
$bootInfo = Get-Content -LiteralPath (Join-Path $bootDrive 'INFO_UF2.TXT') -Raw
if (-not $key -or $key.InstanceId -notmatch '^USB\\VID_239A&PID_00FF\\' -or
    $bootInfo -notmatch '(?m)^Board-ID:[ 	]*SAMD21E18A-NeoKeyTrinkey-v0[ 	]*\r?$') {
    throw 'The bootloader drive does not match the detected Adafruit NeoKey Trinkey M0.'
}
$current = Join-Path $bootDrive 'CURRENT.UF2'
if (Test-Path -LiteralPath $current -PathType Leaf) {
    Copy-Item -LiteralPath $current -Destination $backup
}
if (Get-ChildItem -LiteralPath $backup) { Write-Host "Backup saved to $backup" }

Write-Host 'Copying the verified UF2. Leave the key plugged in while it restarts.'
$copyError = $null
try {
    Copy-Item -LiteralPath $image -Destination $bootDrive
} catch {
    # A UF2 can reboot the target while Windows is finishing its copy.
    $copyError = $_
    if (Test-Path -LiteralPath (Join-Path $bootDrive 'INFO_UF2.TXT')) { throw }
    Write-Host 'The bootloader disconnected during the copy. Checking the new runtime.'
}
try {
    $runtimeDrive = Wait-Drive 'CIRCUITPY' 'boot_out.txt'
    Confirm-Runtime $runtimeDrive
} catch {
    if ($copyError) { Write-Warning $copyError.Exception.Message }
    throw
}
foreach ($name in $FirmwareFiles) {
    Copy-Item -LiteralPath (Join-Path $FirmwareDirectory $name) -Destination $runtimeDrive
}
Confirm-Scripts $runtimeDrive $expected
Write-Host 'CircuitPython 10.3.2 detected. All three agent-key scripts match the release.'

$verify = Request-Yes 'Verify the files and test the USB handshake after reconnecting?'
Write-Host 'Close any CIRCUITPY files and eject CIRCUITPY using File Explorer if Eject is available.'
[void](Read-Host 'Unplug the NeoKey, then press Enter')
Wait-NeoKey $false
Write-Host 'Plug the NeoKey back in without pressing reset. This loads boot.py.'
[void](Wait-NeoKey $true)
if ($verify) {
    $runtimeDrive = Wait-Drive 'CIRCUITPY' 'boot_out.txt'
    Confirm-Runtime $runtimeDrive
    Confirm-Scripts $runtimeDrive $expected
    Write-Host 'The board rebooted into CircuitPython 10.3.2 and all three scripts still match after reconnect.'
    Confirm-Handshake
    Write-Host 'To check the LED and controls with agent-key installed, run agentkey.exe doctor and agentkey.exe demo.'
}
