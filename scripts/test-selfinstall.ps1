# Tests the agent installing itself when it is opened from Explorer, and
# uninstalling from Settings > Apps (#59, Phase 1 plan part 29, PR-5). The
# double click is played by ASKORUS_LAUNCH=click (what the agent's early
# start gives itself after taking its console window away); the install and
# uninstall windows are answered by ASKORUS_TEST_UI_ANSWER and
# ASKORUS_TEST_UI_CHECKS, and what the agent showed is written to a file.
# It checks: Cancel installs nothing; Install writes the program as a new
# file (no mark of the internet), sets PATH and start at sign-in, makes the
# Start menu shortcut and the uninstall entry, starts the agent and opens
# its setup window, and lets the update lock go; opened again, a file of the
# same or a newer version replaces nothing (decision C) and opens the setup
# window; the installed agent opened while off starts; the Start menu's
# start opens the setup window of a running agent; an agent at the install
# place makes a missing entry and shortcut once (decision G) and does not
# make a deleted shortcut again; `start` run as the Start menu shortcut
# runs it (a console window of its own, minimized) starts itself again
# without the window once and does not loop (R-216); uninstall-ui removes all it made and keeps
# the settings unless asked; an old or broken install is left as it is
# with the install line. From the review of #88: a plain go build (no
# official mark) installs nothing and a file that is not the installed one
# cannot uninstall; another program's Run value is left through install
# and uninstall; two installs at once install one whole file and leave no
# copy; an install place reached through a junction is refused and nothing
# is written through it.
# Nothing of the real install is touched: the install place (LOCALAPPDATA),
# the agent folder (ASKORUS_AGENT_DIR, with a port of its own), the temp
# folder, the Start menu (ASKORUS_TEST_START_MENU) and the registry
# (ASKORUS_TEST_REG_ROOT, a key under HKCU\Software\Askorus-test) are the
# test's own, and the agent takes those only in a test run
# (ASKORUS_TEST_NO_TAILNET: no Tailscale node, no phone can reach it). The
# real Run key and the real uninstall entry are checked to be as they were.
# Exit code 0 only if all pass.
#   powershell -NoProfile -File scripts\test-selfinstall.ps1 [-Keep]
# Keep this file ASCII: Windows PowerShell 5.1 reads scripts without a BOM
# as the ANSI code page.
param([switch]$Keep)
$ErrorActionPreference = 'Stop'
$root = Split-Path -Parent $PSScriptRoot
$agentSrc = Join-Path $root 'agent'
$T = Join-Path ([IO.Path]::GetTempPath()) ('askorus-selfinstall-test-' + [Guid]::NewGuid().ToString('N').Substring(0, 8))
New-Item -ItemType Directory -Path $T | Out-Null
$failed = @()

function Check([string]$name, [bool]$ok, $detail) {
    if ($ok) { Write-Output "   ok   $name" } else { Write-Output "   FAIL $name"; if ($detail) { $detail | ForEach-Object { "        $_" } }; $script:failed += $name }
}

function WaitFor([scriptblock]$cond, [int]$sec) {
    $end = (Get-Date).AddSeconds($sec)
    while ((Get-Date) -lt $end) {
        if (& $cond) { return $true }
        Start-Sleep -Milliseconds 250
    }
    return [bool](& $cond)
}

# The real Run key's values and the real uninstall entry, to see the test
# did not change them (read only).
function RealKeys() {
    $k = Get-ItemProperty -Path 'HKCU:\Software\Microsoft\Windows\CurrentVersion\Run' -ErrorAction SilentlyContinue
    $run = ''
    if ($k) { $run = (($k.PSObject.Properties | Where-Object { $_.Name -notlike 'PS*' } | ForEach-Object { $_.Name + '=' + $_.Value }) -join '|') }
    $entry = Test-Path 'HKCU:\Software\Microsoft\Windows\CurrentVersion\Uninstall\Askorus'
    $p = (Get-ItemProperty -Path 'HKCU:\Environment' -Name Path -ErrorAction SilentlyContinue).Path
    return "$run#$entry#$p"
}

$port = 19797 + (Get-Random -Maximum 1000)
$agentDir = Join-Path $T 'agent'
$trayDir = Join-Path $agentDir 'test-tray'
$up = Join-Path $T 'up'
$lad = Join-Path $T 'localappdata'
$tmp = Join-Path $T 'temp'
$menu = Join-Path $T 'startmenu'
$ui = Join-Path $T 'ui.txt'
$folder = Join-Path $lad 'Programs\Askorus'
$uexe = Join-Path $folder 'askorus-agent.exe'
$reg = 'Software\Askorus-test\it-' + [Guid]::NewGuid().ToString('N').Substring(0, 8)
$regRun = "HKCU:\$reg\Software\Microsoft\Windows\CurrentVersion\Run"
$regEntry = "HKCU:\$reg\Software\Microsoft\Windows\CurrentVersion\Uninstall\Askorus"
$regEnv = "HKCU:\$reg\Environment"
$link = Join-Path $menu 'Askorus.lnk'
$marker = Join-Path $folder 'askorus-shell.txt'
New-Item -ItemType Directory -Path $agentDir, (Join-Path $T 'ask'), $up, $lad, $tmp | Out-Null
# opencodePath names no program: uninstall -all must not run this PC's
# opencode for its judge cleanup.
$cfg = @{ port = $port; folders = @(); ask = @{ folder = (Join-Path $T 'ask') }; opencodePath = (Join-Path $T 'no-opencode.exe') } | ConvertTo-Json
[IO.File]::WriteAllText((Join-Path $agentDir 'agent.json'), $cfg, (New-Object Text.UTF8Encoding $false))
$realBefore = RealKeys

function Running() {
    if (-not (Test-Path $uexe)) { return $false }
    return (@(& $uexe status)[0] -eq 'running')
}
function Shown() {
    $p = Join-Path $trayDir 'shown.txt'
    if (-not (Test-Path $p)) { return 0 }
    return @(Get-Content $p | Where-Object { $_ -eq 'show-setup' }).Count
}
function UI() {
    if (-not (Test-Path $ui)) { return @() }
    return @(Get-Content -Encoding UTF8 $ui)
}
function Said([string]$kind) { return [bool](UI | Where-Object { $_ -like "say $kind *" -or $_ -eq "say $kind" }) }
function Forms() { return @(UI | Where-Object { $_ -like 'form *' }).Count }
function ClearUI() { Remove-Item -Force -ErrorAction SilentlyContinue $ui }
function Hash([string]$p) { return (Get-FileHash -Algorithm SHA256 $p).Hash }
function RegValue([string]$key, [string]$name) {
    $k = Get-ItemProperty -Path $key -Name $name -ErrorAction SilentlyContinue
    if (-not $k) { return $null }
    return $k.$name
}
function OnPath() { $p = RegValue $regEnv 'Path'; return [bool]$p -and (($p -split ';') -contains $folder) }
# Click: the file opened from Explorer, the window answered.
function Click([string]$exe, [string]$answer = 'cancel', [string]$checks = '') {
    $env:ASKORUS_LAUNCH = 'click'
    $env:ASKORUS_TEST_UI_ANSWER = $answer
    $env:ASKORUS_TEST_UI_CHECKS = $checks
    try { $out = & $exe 2>&1 | ForEach-Object { "$_" } } finally {
        Remove-Item Env:ASKORUS_LAUNCH, Env:ASKORUS_TEST_UI_ANSWER, Env:ASKORUS_TEST_UI_CHECKS -ErrorAction SilentlyContinue
    }
    return $out
}
function UninstallUI([string]$answer, [string]$checks) {
    $env:ASKORUS_TEST_UI_ANSWER = $answer
    $env:ASKORUS_TEST_UI_CHECKS = $checks
    try { $out = & $uexe uninstall-ui 2>&1 | ForEach-Object { "$_" } } finally {
        Remove-Item Env:ASKORUS_TEST_UI_ANSWER, Env:ASKORUS_TEST_UI_CHECKS -ErrorAction SilentlyContinue
    }
    return $out
}
function AgentLog([int]$n = 8) {
    $l = Join-Path $agentDir 'logs\agent.log'
    if (Test-Path $l) { return @(Get-Content $l -Tail $n) }
    return @()
}

$saved = @{}
foreach ($k in 'ASKORUS_AGENT_DIR', 'ASKORUS_TEST_NO_TAILNET', 'ASKORUS_TEST_TRAY', 'LOCALAPPDATA', 'TEMP', 'TMP',
    'ASKORUS_TEST_REG_ROOT', 'ASKORUS_TEST_START_MENU', 'ASKORUS_TEST_UI_LOG', 'CGO_ENABLED') {
    $saved[$k] = [Environment]::GetEnvironmentVariable($k)
}
try {
    Write-Output '== build test releases (9.1.0, 9.1.1), an old one (0.4.9) and a plain build'
    # As release.ps1 marks them (main.official), and taking the test places
    # (main.testSeams, never in a release). The plain build says a release
    # version but is not marked: it must not install itself.
    $env:CGO_ENABLED = '0'
    $built = $true
    Push-Location $agentSrc
    try {
        foreach ($v in '9.1.0', '9.1.1', '0.4.9', 'plain') {
            $flags = "-X main.version=$v -X main.official=1 -X main.testSeams=1"
            if ($v -eq 'plain') { $flags = '-X main.version=9.1.0 -X main.testSeams=1' }
            $out = & go build -trimpath -tags ts_omit_peerapiserver,ts_omit_c2n,ts_omit_logtail -ldflags $flags -o (Join-Path $up "$v.exe") ./cmd/askorus-agent 2>&1
            if ($LASTEXITCODE -ne 0) { $built = $false; $out | ForEach-Object { "        $_" } }
        }
    } finally { Pop-Location }
    Check 'the test releases build' $built $null
    if (-not $built) { throw 'the test releases did not build' }
    # The downloaded file, with the mark of the internet.
    $dl = Join-Path $T 'Downloads\askorus-agent.exe'
    New-Item -ItemType Directory -Path (Split-Path -Parent $dl) | Out-Null
    Copy-Item (Join-Path $up '9.1.0.exe') $dl
    Set-Content -Path $dl -Stream Zone.Identifier -Value "[ZoneTransfer]`r`nZoneId=3"

    # Only the test agent sees these.
    $env:ASKORUS_AGENT_DIR = $agentDir
    $env:ASKORUS_TEST_NO_TAILNET = '1'
    $env:ASKORUS_TEST_TRAY = 'headless'
    $env:LOCALAPPDATA = $lad
    $env:TEMP = $tmp
    $env:TMP = $tmp
    $env:ASKORUS_TEST_REG_ROOT = $reg
    $env:ASKORUS_TEST_START_MENU = $menu
    $env:ASKORUS_TEST_UI_LOG = $ui

    Write-Output '== a plain go build and a file that is not installed change nothing'
    $out = Click (Join-Path $up 'plain.exe') 'ok'
    Check 'a plain build says it is for development' ((Said 'dev-build') -and ((Forms) -eq 0)) ((UI) + $out)
    ClearUI
    $env:ASKORUS_TEST_UI_ANSWER = 'ok'
    try { $out = & $dl uninstall-ui 2>&1 | ForEach-Object { "$_" } } finally { Remove-Item Env:ASKORUS_TEST_UI_ANSWER }
    Check 'uninstall-ui of a downloaded file is refused' ((Said 'uninstall-refused') -and ((Forms) -eq 0)) ((UI) + $out)
    Check 'nothing installed' (-not (Test-Path $folder) -and -not (Test-Path $link) -and -not (Test-Path "HKCU:\$reg")) $null
    ClearUI

    Write-Output '== Cancel installs nothing'
    $out = Click $dl 'cancel'
    Check 'the install window was shown' ((Forms) -eq 1) ((UI) + $out)
    Check 'nothing installed' (-not (Test-Path $folder) -and -not (Test-Path $link) -and -not (Test-Path "HKCU:\$reg")) $null

    Write-Output '== Install'
    ClearUI
    $out = Click $dl 'ok'
    Check 'installed, said so' ((Test-Path $uexe) -and (Said 'installed')) ((UI) + $out)
    Check 'the same program' ((Test-Path $uexe) -and ((Hash $uexe) -eq (Hash $dl))) $null
    Check 'without the mark of the internet (decision T)' (-not (Get-Item $uexe -Stream Zone.Identifier -ErrorAction SilentlyContinue)) $null
    Check 'starts at sign-in (test key)' ((RegValue $regRun 'Askorus Agent') -eq ('"' + $uexe + '" start')) (RegValue $regRun 'Askorus Agent')
    Check 'on PATH (test key)' (OnPath) (RegValue $regEnv 'Path')
    Check 'the Start menu shortcut' (Test-Path $link) $null
    Check 'the Settings > Apps entry' ((RegValue $regEntry 'UninstallString') -eq ('"' + $uexe + '" uninstall-ui')) (RegValue $regEntry 'UninstallString')
    Check 'the marker says the version' ((Test-Path $marker) -and ((Get-Content -Raw $marker).Trim() -eq '9.1.0')) $null
    Check 'the agent runs' (WaitFor { Running } 20) (AgentLog)
    Check 'its setup window opened' (WaitFor { (Shown) -ge 1 } 20) (AgentLog)
    Check 'the update lock is let go' (-not (Test-Path (Join-Path $agentDir 'update.lock'))) $null

    Write-Output '== opened again: nothing replaced (decision C)'
    ClearUI
    $shown = Shown
    $out = Click $dl 'ok'
    Check 'no install window' ((Forms) -eq 0) ((UI) + $out)
    Check 'the setup window opened again' (WaitFor { (Shown) -gt $shown } 10) $null
    Copy-Item (Join-Path $up '9.1.1.exe') (Join-Path $T 'Downloads\new.exe')
    ClearUI
    $shown = Shown
    $out = Click (Join-Path $T 'Downloads\new.exe') 'ok'
    Check 'a newer file says how to update' ((Said 'newer-file') -and ((Forms) -eq 0)) ((UI) + $out)
    Check 'and replaces nothing' ((Hash $uexe) -eq (Hash $dl)) $null
    Check 'and opens the setup window' (WaitFor { (Shown) -gt $shown } 10) $null

    Write-Output '== the Start menu: start opens the window of a running agent'
    $shown = Shown
    $env:ASKORUS_LAUNCH = 'shortcut'
    try { $out = & $uexe start 2>&1 | ForEach-Object { "$_" } } finally { Remove-Item Env:ASKORUS_LAUNCH }
    Check 'the setup window opened' (WaitFor { (Shown) -gt $shown } 10) $out

    Write-Output '== the installed agent opened while off starts'
    & $uexe shutdown 2>&1 | Out-Null
    Check 'stopped' (WaitFor { -not (Running) } 20) $null
    ClearUI
    $out = Click $uexe 'ok'
    Check 'it starts' (WaitFor { Running } 20) ((UI) + $out + (AgentLog))
    Check 'with no window or message' ((UI).Count -eq 0) (UI)

    Write-Output '== decision G: a missing entry and shortcut made once, a deleted shortcut not again'
    & $uexe shutdown 2>&1 | Out-Null
    Check 'stopped' (WaitFor { -not (Running) } 20) $null
    Remove-Item -Force $marker, $link
    Remove-Item -Recurse -Force $regEntry
    $out = & $uexe start 2>&1 | ForEach-Object { "$_" }
    Check 'the entry is made' (WaitFor { (RegValue $regEntry 'UninstallString') -ne $null } 20) ($out + (AgentLog))
    Check 'and the shortcut' (WaitFor { (Test-Path $link) -and (Test-Path $marker) } 10) $null
    & $uexe shutdown 2>&1 | Out-Null
    Check 'stopped' (WaitFor { -not (Running) } 20) $null
    Remove-Item -Force $link
    Remove-Item -Recurse -Force $regEntry
    [IO.File]::WriteAllText($marker, "9.0.0`n")
    $out = & $uexe start 2>&1 | ForEach-Object { "$_" }
    Check 'after an update the entry is written again' (WaitFor { ((Get-Content -Raw $marker).Trim() -eq '9.1.0') -and ((RegValue $regEntry 'DisplayVersion') -eq '9.1.0') } 20) ($out + (AgentLog))
    Check 'but the deleted shortcut is not made again' (-not (Test-Path $link)) $null

    Write-Output '== start as the shortcut runs it: early starts it again once, with no window (R-216)'
    & $uexe shutdown 2>&1 | Out-Null
    Check 'stopped' (WaitFor { -not (Running) } 20) $null
    $shown = Shown
    $logAt = @(Get-Content (Join-Path $agentDir 'logs\agent.log')).Count
    $p = Start-Process -FilePath $uexe -ArgumentList 'start' -WindowStyle Minimized -PassThru
    Check 'the console process ends at once' (WaitFor { $p.HasExited } 10) $null
    Check 'the agent starts' (WaitFor { Running } 30) (AgentLog)
    Check 'its setup window opened' (WaitFor { (Shown) -gt $shown } 20) $null
    Check 'early took the console window away (the agent knows the Start menu started it)' ([bool](@(Get-Content (Join-Path $agentDir 'logs\agent.log')) | Select-Object -Skip $logAt | Where-Object { $_ -like '*started from Explorer or the Start menu*' })) (AgentLog)
    Start-Sleep -Seconds 2
    $n = @(Get-Process | Where-Object { $_.Path -eq $uexe }).Count
    Check 'no start loop (only the agent and its icon run)' ($n -eq 2) "processes: $n"

    Write-Output '== uninstall-ui: Cancel changes nothing, then it removes what it made'
    $out = UninstallUI 'cancel' ''
    Check 'cancel keeps all' ((Running) -and (Test-Path $uexe) -and ((RegValue $regEntry 'UninstallString') -ne $null)) $out
    ClearUI
    $agentPID = [int](Get-Content -Raw (Join-Path $agentDir 'agent.pid')).Trim()
    $out = UninstallUI 'ok' ''
    Check 'said so' (Said 'uninstalled') ((UI) + $out)
    Check 'the agent stopped' (WaitFor { -not (Get-Process -Id $agentPID -ErrorAction SilentlyContinue) } 10) $null
    Check 'the install folder is gone' (-not (Test-Path $folder)) (Get-ChildItem $folder -ErrorAction SilentlyContinue)
    Check 'the program went to the temp folder' (@(Get-ChildItem $tmp -Filter 'askorus-agent-removed-*.exe').Count -eq 1) $null
    Check 'no start at sign-in' ((RegValue $regRun 'Askorus Agent') -eq $null) $null
    Check 'not on PATH' (-not (OnPath)) (RegValue $regEnv 'Path')
    Check 'no entry, no shortcut' (-not (Test-Path $regEntry) -and -not (Test-Path $link)) $null
    Check 'the settings stay' (Test-Path (Join-Path $agentDir 'agent.json')) $null

    Write-Output '== an old or broken install is left as it is'
    New-Item -ItemType Directory -Path $folder | Out-Null
    Copy-Item (Join-Path $up '0.4.9.exe') $uexe
    ClearUI
    $out = Click $dl 'ok'
    Check 'an old one: the install line' ((Said 'old-install') -and [bool](UI | Where-Object { $_ -like 'clipboard irm *' })) ((UI) + $out)
    Check 'and it is not replaced' ((Hash $uexe) -eq (Hash (Join-Path $up '0.4.9.exe'))) $null
    [IO.File]::WriteAllText($uexe, 'not a program')
    ClearUI
    $out = Click $dl 'ok'
    Check 'a broken one: the install line' (Said 'broken-install') ((UI) + $out)
    Check 'and it is not replaced' ((Get-Content -Raw $uexe) -eq 'not a program') $null
    Remove-Item -Recurse -Force $folder

    Write-Output '== uninstall-ui with the settings'
    ClearUI
    $out = Click $dl 'ok' '00'
    Check 'installed without PATH and start at sign-in' ((Said 'installed') -and -not (OnPath) -and ((RegValue $regRun 'Askorus Agent') -eq $null)) ((UI) + $out)
    Check 'the agent runs' (WaitFor { Running } 20) (AgentLog)
    ClearUI
    $out = UninstallUI 'ok' '1'
    Check 'said so' (Said 'uninstalled-all') ((UI) + $out)
    Check 'the agent folder is gone' (WaitFor { -not (Test-Path $agentDir) } 10) (Get-ChildItem $agentDir -ErrorAction SilentlyContinue)
    Check 'the install folder is gone' (-not (Test-Path $folder)) $null

    Write-Output '== the Run value of another program is left (#88 review)'
    New-Item -Path $regRun -Force | Out-Null
    $otherRun = '"C:\Other\askorus-agent.exe" start'
    New-ItemProperty -Path $regRun -Name 'Askorus Agent' -Value $otherRun -Force | Out-Null
    New-Item -ItemType Directory -Path $agentDir -Force | Out-Null
    [IO.File]::WriteAllText((Join-Path $agentDir 'agent.json'), $cfg, (New-Object Text.UTF8Encoding $false))
    ClearUI
    $out = Click $dl 'ok'
    Check 'installed, start at sign-in left as it was' ((Said 'install-partly') -and ((RegValue $regRun 'Askorus Agent') -eq $otherRun)) ((UI) + $out)
    Check 'the agent runs' (WaitFor { Running } 20) (AgentLog)
    ClearUI
    $out = UninstallUI 'ok' ''
    Check 'uninstalled' (Said 'uninstalled') ((UI) + $out)
    Check 'and the other Run value stays' ((RegValue $regRun 'Askorus Agent') -eq $otherRun) $null
    Remove-ItemProperty -Path $regRun -Name 'Askorus Agent'

    Write-Output '== the install lock held by another change: uninstall waits (#88 review)'
    ClearUI
    $out = Click $dl 'ok' '00'
    Check 'installed' (Said 'installed') ((UI) + $out)
    Check 'the agent runs' (WaitFor { Running } 20) (AgentLog)
    $installLock = Join-Path $lad 'Askorus\install-lock\update.lock'
    Check 'the lock is under LOCALAPPDATA' (Test-Path (Split-Path -Parent $installLock)) $null
    [IO.File]::WriteAllText($installLock, "$PID`n")
    ClearUI
    $out = UninstallUI 'ok' ''
    Check 'Settings > Apps says busy and changes nothing' ((Said 'busy') -and (Running) -and ((RegValue $regEntry 'UninstallString') -ne $null)) ((UI) + $out)
    # It says why on stderr: PowerShell 5.1 would stop on that line.
    $ErrorActionPreference = 'Continue'
    try { $out = & $uexe uninstall -yes 2>&1 | ForEach-Object { "$_" }; $code = $LASTEXITCODE } finally { $ErrorActionPreference = 'Stop' }
    $LASTEXITCODE = $code
    Check 'the terminal uninstall is refused too' (($LASTEXITCODE -ne 0) -and (Running) -and (Test-Path $uexe)) $out
    Remove-Item -Force $installLock

    Write-Output '== uninstall-ui with the settings leaves a file the agent did not make (#88 review)'
    [IO.File]::WriteAllText((Join-Path $agentDir 'notes.txt'), 'mine')
    ClearUI
    $out = UninstallUI 'ok' '1'
    Check 'said what was left' (Said 'uninstall-left') ((UI) + $out)
    $names = (@(Get-ChildItem -Force $agentDir | ForEach-Object { $_.Name }) -join ',')
    Check 'only that file stays' ($names -eq 'notes.txt') $names
    Check 'the install folder is gone' (-not (Test-Path $folder)) $null
    Check 'no entry' (-not (Test-Path $regEntry)) $null
    Remove-Item -Recurse -Force $agentDir
    New-Item -ItemType Directory -Path $agentDir | Out-Null
    [IO.File]::WriteAllText((Join-Path $agentDir 'agent.json'), $cfg, (New-Object Text.UTF8Encoding $false))

    Write-Output '== two installs at once: one installs, nothing is replaced (#88 review)'
    $new = Join-Path $T 'Downloads\new.exe'
    Copy-Item (Join-Path $up '9.1.1.exe') $new -Force
    ClearUI
    $env:ASKORUS_LAUNCH = 'click'
    $env:ASKORUS_TEST_UI_ANSWER = 'ok'
    $env:ASKORUS_TEST_UI_CHECKS = '00'
    try {
        $p1 = Start-Process -FilePath $dl -NoNewWindow -PassThru
        $p2 = Start-Process -FilePath $new -NoNewWindow -PassThru
    } finally { Remove-Item Env:ASKORUS_LAUNCH, Env:ASKORUS_TEST_UI_ANSWER, Env:ASKORUS_TEST_UI_CHECKS -ErrorAction SilentlyContinue }
    Check 'both end' (WaitFor { $p1.HasExited -and $p2.HasExited } 90) $null
    $h = ''
    if (Test-Path $uexe) { $h = Hash $uexe }
    Check 'one installed' (@(UI | Where-Object { $_ -like 'say installed *' }).Count -eq 1) (UI)
    Check 'it is one of the two files, whole' (($h -eq (Hash $dl)) -or ($h -eq (Hash $new))) $h
    Check 'no copy is left' (@(Get-ChildItem $folder -Filter 'askorus-agent.install-*.exe').Count -eq 0) (Get-ChildItem $folder)
    & $uexe shutdown 2>&1 | Out-Null

    Write-Output '== an install folder reached through a junction is not installed into (#88 review)'
    $ladJ = Join-Path $T 'lad-junction'
    $elsewhere = Join-Path $T 'elsewhere'
    New-Item -ItemType Directory -Path $ladJ, $elsewhere | Out-Null
    cmd /c mklink /J (Join-Path $ladJ 'Programs') $elsewhere | Out-Null
    $env:LOCALAPPDATA = $ladJ
    ClearUI
    try { $out = Click $dl 'ok' } finally { $env:LOCALAPPDATA = $lad }
    Check 'refused' (Said 'install-failed') ((UI) + $out)
    Check 'nothing written through it' (@(Get-ChildItem -Recurse $elsewhere).Count -eq 0) (Get-ChildItem -Recurse $elsewhere)
    cmd /c rmdir (Join-Path $ladJ 'Programs') | Out-Null
} finally {
    if (Test-Path $uexe) { & $uexe shutdown 2>&1 | Out-Null }
    foreach ($k in $saved.Keys) { [Environment]::SetEnvironmentVariable($k, $saved[$k]) }
    if (Test-Path "HKCU:\$reg") { Remove-Item -Recurse -Force "HKCU:\$reg" }
    $parent = 'HKCU:\Software\Askorus-test'
    if ((Test-Path $parent) -and -not (Get-ChildItem $parent) -and -not (Get-Item $parent).ValueCount) { Remove-Item -Force $parent }
    Check 'the test registry key is gone' (-not (Test-Path "HKCU:\$reg")) $null
    Check 'the real Run key, PATH and uninstall entry are as they were' ((RealKeys) -eq $realBefore) $null
    if ($Keep) { Write-Output "kept: $T" } else { Start-Sleep -Milliseconds 500; Remove-Item -Recurse -Force $T -ErrorAction SilentlyContinue }
}
if ($failed.Count -eq 0) { Write-Output 'ALL PASSED'; exit 0 }
Write-Output ("FAILED: " + $failed.Count)
exit 1
