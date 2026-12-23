# Tests the agent's taskbar icon process on Windows (#59, Phase 1 plan part
# 29) without showing an icon: the test agent runs its icon as `tray-ui
# -headless` (ASKORUS_TEST_TRAY=headless), which talks to the agent over the
# same pipes as the real icon and through files in <agent folder>\test-tray
# to this script. It checks that the icon comes up and gets the state, that
# the agent lives on when the icon dies and starts it again, that an icon
# that keeps dying is left off while the agent runs, that an update from the
# icon goes from an old version to a new one and back when the new one dies,
# that the setup window opens by itself before setup is done and on
# `tray show`, that a device is disconnected from it (PR-4), and that
# shutdown and the icon's Quit end both.
# Nothing of the real install is touched: the agent folder
# (ASKORUS_AGENT_DIR, with a port number of its own), the ask folder and the
# install place (LOCALAPPDATA, only for the test agent) are temp folders.
# The test agent runs without its Tailscale node (ASKORUS_TEST_NO_TAILNET):
# it signs in nowhere and no phone can reach it. The update releases are
# signed by a throwaway key and read from a folder
# (scripts\testdata\update-seams.go.txt). Nothing writes the Run key; the
# test checks it is as it was. Exit code 0 only if all pass.
#   powershell -NoProfile -File scripts\test-tray.ps1 [-Keep]
# Keep this file ASCII: Windows PowerShell 5.1 reads scripts without a BOM
# as the ANSI code page.
param([switch]$Keep)
$ErrorActionPreference = 'Stop'
$root = Split-Path -Parent $PSScriptRoot
$agentSrc = Join-Path $root 'agent'
$T = Join-Path ([IO.Path]::GetTempPath()) ('askorus-tray-test-' + [Guid]::NewGuid().ToString('N').Substring(0, 8))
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

# The Run key's values, to see the test did not change them (read only).
function RunKey() {
    $k = Get-ItemProperty -Path 'HKCU:\Software\Microsoft\Windows\CurrentVersion\Run' -ErrorAction SilentlyContinue
    if (-not $k) { return '' }
    return (($k.PSObject.Properties | Where-Object { $_.Name -notlike 'PS*' } | ForEach-Object { $_.Name + '=' + $_.Value }) -join '|')
}

$port = 18797 + (Get-Random -Maximum 1000)
$agentDir = Join-Path $T 'agent'
$trayDir = Join-Path $agentDir 'test-tray'
$files = Join-Path $agentDir 'test-update'
$up = Join-Path $T 'up'
$lad = Join-Path $T 'localappdata'
$uexe = Join-Path $lad 'Programs\Askorus\askorus-agent.exe'
New-Item -ItemType Directory -Path $agentDir, (Join-Path $T 'ask'), $up, (Split-Path -Parent $uexe) | Out-Null
$cfg = @{ port = $port; folders = @(); ask = @{ folder = (Join-Path $T 'ask') } } | ConvertTo-Json
[IO.File]::WriteAllText((Join-Path $agentDir 'agent.json'), $cfg, (New-Object Text.UTF8Encoding $false))
# One paired phone, made up: its token is nothing a phone could hold.
$dev = '[{"id":"ab12","name":"Test phone","tokenHash":"x","createdAt":"2026-12-08T00:00:00Z"}]'
[IO.File]::WriteAllText((Join-Path $agentDir 'devices.json'), $dev, (New-Object Text.UTF8Encoding $false))
$runBefore = RunKey

# ReadShared reads a file the icon or the agent may be writing at this
# moment (R-265): it allows them their open file, where ReadAllText stops
# with 'being used by another process' and keeps them from writing
# meanwhile. A file that cannot be read for another reason still fails.
function ReadShared([string]$path) {
    $f = New-Object IO.FileStream($path, [IO.FileMode]::Open, [IO.FileAccess]::Read, ([IO.FileShare]'ReadWrite, Delete'))
    try { return (New-Object IO.StreamReader($f)).ReadToEnd() } finally { $f.Dispose() }
}

function Running() {
    if (-not (Test-Path $uexe)) { return $false }
    return (@(& $uexe status)[0] -eq 'running')
}
function AgentPID() {
    $p = Join-Path $agentDir 'agent.pid'
    if (-not (Test-Path $p)) { return 0 }
    $s = (Get-Content -Raw $p -ErrorAction SilentlyContinue)
    if (-not $s) { return 0 }
    return [int]($s.Trim())
}
function TrayPID() {
    $p = Join-Path $trayDir 'pid'
    if (-not (Test-Path $p)) { return 0 }
    $s = (Get-Content -Raw $p -ErrorAction SilentlyContinue)
    if (-not $s) { return 0 }
    return [int]($s.Trim())
}
function Alive([int]$id) { return ($id -gt 0) -and [bool](Get-Process -Id $id -ErrorAction SilentlyContinue) }
function TrayState() {
    $p = Join-Path $trayDir 'state.json'
    if (-not (Test-Path $p)) { return $null }
    try { return (ReadShared $p | ConvertFrom-Json) } catch { return $null }
}
function SetupView() {
    $p = Join-Path $trayDir 'setup.json'
    if (-not (Test-Path $p)) { return $null }
    try { return (ReadShared $p | ConvertFrom-Json) } catch { return $null }
}
function Shown() {
    $p = Join-Path $trayDir 'shown.txt'
    if (-not (Test-Path $p)) { return 0 }
    return @(Get-Content $p | Where-Object { $_ -eq 'show-setup' }).Count
}
function Notes() {
    $p = Join-Path $trayDir 'notes.txt'
    if (-not (Test-Path $p)) { return '' }
    return ReadShared $p
}
# Send: request lines from the icon, as a person's choice in its menu.
function Send([string[]]$lines) {
    $tmp = Join-Path $trayDir 'send.tmp'
    [IO.File]::WriteAllText($tmp, (($lines -join "`n") + "`n"), (New-Object Text.UTF8Encoding $false))
    Move-Item -Force $tmp (Join-Path $trayDir 'send')
}
function Progress() {
    $p = Join-Path $agentDir 'update-progress.json'
    if (-not (Test-Path $p)) { return $null }
    try { return (ReadShared $p | ConvertFrom-Json) } catch { return $null }
}
function UpdateDetail() {
    $d = @()
    $p = Join-Path $agentDir 'update-progress.json'
    if (Test-Path $p) { $d += Get-Content $p }
    $o = Join-Path $agentDir 'logs\update.out'
    if (Test-Path $o) { $d += Get-Content $o -Tail 5 }
    return $d
}
function AgentLog([int]$n = 8) {
    $l = Join-Path $agentDir 'logs\agent.log'
    if (Test-Path $l) { return @(Get-Content $l -Tail $n) }
    return @()
}
# NewChild waits for an icon process other than $old that has the state.
function NewChild([int]$old, [int]$sec = 20) {
    return (WaitFor { $p = TrayPID; ($p -ne $old) -and (Alive $p) -and ((TrayState) -ne $null) } $sec)
}
# Update <version>: a release of it, then Check for updates and Update in
# the icon's menu, and the wait for the update's end.
function Update([string]$v) {
    & (Join-Path $up "$v.exe") test-release $files $v (Join-Path $up "$v.exe")
    if ($LASTEXITCODE -ne 0) { throw "test-release $v failed" }
    Remove-Item -Force -ErrorAction SilentlyContinue (Join-Path $agentDir 'update.json'), (Join-Path $agentDir 'update-progress.json')
    Send '{"do":"update-check"}'
    $seen = WaitFor { (Notes).Contains($v) } 30
    Check "Check for updates finds $v and says so in a balloon" $seen (Notes)
    Send ('{"do":"update-start","arg":"' + $v + '"}')
    [void](WaitFor { $p = Progress; $p -and (@('done', 'rolled-back', 'failed', 'not-taken') -contains $p.state) } 160)
}

$saved = @{}
foreach ($k in 'ASKORUS_AGENT_DIR', 'ASKORUS_TEST_NO_TAILNET', 'ASKORUS_TEST_TRAY', 'ASKORUS_TEST_TRAY_RETRY_MS', 'LOCALAPPDATA', 'CGO_ENABLED') {
    $saved[$k] = [Environment]::GetEnvironmentVariable($k)
}
try {
    Write-Output '== a file being written can be read (R-265)'
    New-Item -ItemType Directory -Force -Path $trayDir | Out-Null
    $held = Join-Path $trayDir 'notes.txt'
    $w = New-Object IO.FileStream($held, [IO.FileMode]::Create, [IO.FileAccess]::Write, ([IO.FileShare]'ReadWrite'))
    try {
        $w.Write([Text.Encoding]::ASCII.GetBytes("a balloon`n"), 0, 10)
        $w.Flush()
        $got = try { Notes } catch { "$_" }
    } finally { $w.Dispose() }
    Check 'the balloons are read while the icon has their file open' ($got -eq "a balloon`n") $got
    $w = New-Object IO.FileStream($held, [IO.FileMode]::Open, [IO.FileAccess]::Write, ([IO.FileShare]'None'))
    $got = try { [void](Notes); 'read' } catch { 'failed' } finally { $w.Dispose() }
    Check 'a file that is locked still fails' ($got -eq 'failed') $got
    Remove-Item -Force $held

    Write-Output '== build three test releases (9.0.1, 9.0.2, 9.0.3)'
    $overlay = @{ Replace = @{ (Join-Path $agentSrc 'cmd\askorus-agent\zz_update_seams_test_build.go') = (Join-Path $root 'scripts\testdata\update-seams.go.txt') } } | ConvertTo-Json
    [IO.File]::WriteAllText((Join-Path $up 'overlay.json'), $overlay, (New-Object Text.UTF8Encoding $false))
    $env:CGO_ENABLED = '0'
    $built = $true
    Push-Location $agentSrc
    try {
        foreach ($v in '9.0.1', '9.0.2', '9.0.3') {
            $out = & go build -trimpath -overlay (Join-Path $up 'overlay.json') -tags ts_omit_peerapiserver,ts_omit_c2n,ts_omit_logtail -ldflags "-X main.version=$v" -o (Join-Path $up "$v.exe") ./cmd/askorus-agent 2>&1
            if ($LASTEXITCODE -ne 0) { $built = $false; $out | ForEach-Object { "        $_" } }
        }
    } finally { Pop-Location }
    Check 'the test releases build' $built $null
    if (-not $built) { throw 'the test releases did not build' }

    # Only the test agent sees these: its install place, its folder, and
    # its icon without a window.
    $env:ASKORUS_AGENT_DIR = $agentDir
    $env:ASKORUS_TEST_NO_TAILNET = '1'
    $env:ASKORUS_TEST_TRAY = 'headless'
    $env:ASKORUS_TEST_TRAY_RETRY_MS = '500'
    $env:LOCALAPPDATA = $lad
    Copy-Item (Join-Path $up '9.0.1.exe') $uexe

    Write-Output '== the icon comes up with the agent and gets its state'
    $out = & $uexe start 2>&1 | ForEach-Object { "$_" }
    Check 'the agent starts' (WaitFor { Running } 20) $out
    $up1 = NewChild 0
    $s = TrayState
    Check 'the icon process runs and has the state' $up1 (AgentLog)
    # (Not yet able to update itself: the test's release key comes with the first test release.)
    Check 'the state is the agent''s: version 9.0.1, updates on' ($s -and $s.state.update.current -eq '9.0.1' -and $s.state.update.on) ($s | ConvertTo-Json -Depth 6)
    Check 'the icon has a menu and a tooltip' ($s -and @($s.menu).Count -ge 5 -and $s.tooltip) ($s | ConvertTo-Json -Depth 6)
    Check 'the menu has the setup window (PR-4)' ($s -and $s.state.setup -and ((@($s.menu) -contains 'Open setup') -or (@($s.menu) -contains ([string][char]0xC124 + [char]0xC815 + ' ' + [char]0xB3C4 + [char]0xC6B0 + [char]0xBBF8 + ' ' + [char]0xC5F4 + [char]0xAE30)))) ($s | ConvertTo-Json -Depth 6)
    $agentPid = AgentPID
    $kids = @(Get-CimInstance Win32_Process -Filter "ParentProcessId=$agentPid" | Where-Object { $_.CommandLine -like '*tray-ui*' })
    Check 'the icon is the agent''s child, run as tray-ui' ($kids.Count -eq 1 -and $kids[0].ProcessId -eq (TrayPID)) ($kids | ForEach-Object { $_.CommandLine })

    Write-Output '== the setup window (PR-4)'
    Check 'setup is not done (no Tailscale here): the window opens by itself, once' (WaitFor { (Shown) -eq 1 } 10) (AgentLog)
    $v = SetupView
    $steps = @($v.steps)
    $phone = @($steps | Where-Object { $_.id -eq 'phone' })
    Check 'it has the four steps' ($v -and ((($steps | ForEach-Object { $_.id }) -join ',') -eq 'agent,tailscale,ai,phone')) ($v | ConvertTo-Json -Depth 8)
    Check 'the phone step only opens Google Play: pairing is from the app only (decision I, R-263)' ($phone.Count -eq 1 -and $phone[0].button.Local -eq 'play-store' -and -not $phone[0].button.Request -and $phone[0].mark -eq 'ok') ($phone | ConvertTo-Json -Depth 6)
    $d = @($v.devices)
    Check 'the paired phone is listed with a Disconnect button that asks first' ($d.Count -eq 1 -and $d[0].name -eq 'Test phone' -and $d[0].button.Request.do -eq 'revoke' -and $d[0].button.Request.arg -eq 'ab12' -and $d[0].button.Confirm) ($v | ConvertTo-Json -Depth 8)
    $out = & $uexe tray show 2>&1 | ForEach-Object { "$_" }
    Check 'tray show asks the running agent' ($LASTEXITCODE -eq 0) $out
    Check 'and the icon is told to open the window' (WaitFor { (Shown) -eq 2 } 10) (AgentLog)
    Send '{"do":"revoke","arg":"ab12"}'
    Check 'Disconnect in the window disconnects the phone' (WaitFor { $s = TrayState; $s -and -not $s.state.devices } 10) (AgentLog)
    Check 'the phone step then waits for a phone' (WaitFor { $v = SetupView; $v -and @(@($v.steps) | Where-Object { $_.id -eq 'phone' -and $_.mark -eq 'wait' }).Count -eq 1 } 10) ((SetupView) | ConvertTo-Json -Depth 8)
    $out = & $uexe devices 2>&1 | ForEach-Object { "$_" }
    Check 'and it is gone from the device file' (-not (($out -join "`n") -match 'ab12')) $out
    Send '{"do":"revoke","arg":"ab12"}'
    Check 'a second Disconnect of it is refused and the agent goes on' ((WaitFor { ((AgentLog 40) -join "`n") -match 'request not done.*revoke' } 10) -and (Running)) (AgentLog)

    Write-Output '== a request the agent does not carry out'
    Send '{"do":"ai-login","arg":"claude"}', '{"do":"open-anything","arg":"x"}'
    $logged = WaitFor { ((AgentLog 40) -join "`n") -match 'request not done.*ai-login' } 10
    Check 'ai-login is refused until the setup window has the AI step (PR-6)' $logged (AgentLog)
    Check 'an unknown request is refused and the agent goes on' ((WaitFor { ((AgentLog 40) -join "`n") -match 'request refused' } 10) -and (Running)) (AgentLog)

    Write-Output '== the icon dies: the agent goes on and starts it again'
    $old = TrayPID
    Stop-Process -Id $old -Force
    Start-Sleep -Milliseconds 300
    Check 'the agent still runs' ((Running) -and (AgentPID) -eq $agentPid) (AgentLog)
    Check 'a new icon process comes up' (NewChild $old) (AgentLog)

    Write-Output '== an icon that keeps dying is left off, and the agent runs'
    New-Item -ItemType File -Path (Join-Path $trayDir 'crash') | Out-Null
    Stop-Process -Id (TrayPID) -Force
    $gave = WaitFor { Test-Path (Join-Path $agentDir 'tray-stopped') } 30
    Check 'after more than 3 ends in 10 minutes the agent gives the icon up' $gave (AgentLog)
    $p = TrayPID
    Start-Sleep -Seconds 2
    Check 'no new icon process after that' ((TrayPID) -eq $p -and -not (Alive $p)) $null
    Check 'the agent itself still runs' ((Running) -and (AgentPID) -eq $agentPid) (AgentLog)
    $out = & $uexe check 2>&1 | ForEach-Object { "$_" }
    Check 'check says the icon was left off and how to get it back' ((($out -join "`n") -match 'tray off')) $out
    Remove-Item -Force (Join-Path $trayDir 'crash')
    $out = & $uexe tray off 2>&1 | ForEach-Object { "$_" }
    Check 'tray off' ($LASTEXITCODE -eq 0) $out
    Check 'the give-up is forgotten while the icon is off' (WaitFor { -not (Test-Path (Join-Path $agentDir 'tray-stopped')) } 10) $null
    $out = & $uexe tray status 2>&1 | ForEach-Object { "$_" }
    Check 'tray status: off' ($out[0] -match '^off') $out
    $p = TrayPID
    $out = & $uexe tray on 2>&1 | ForEach-Object { "$_" }
    Check 'tray on brings the icon back' (NewChild $p) $out

    Write-Output '== an update from the icon: 9.0.1 to 9.0.2'
    $oldAgent = AgentPID
    $oldIcon = TrayPID
    Update '9.0.2'
    $p = Progress
    Check 'the update ends as done' ($p -and $p.state -eq 'done') (UpdateDetail)
    Check 'the record says it came from the PC, not a phone' ($p -and $p.by -eq 'pc') (UpdateDetail)
    Check 'the new agent runs' ((WaitFor { (Running) -and (AgentPID) -ne $oldAgent } 20)) (UpdateDetail)
    Check 'it is the new version' ((@(& $uexe version)[0]) -eq 'askorus-agent 9.0.2') $null
    Check 'the old icon ended with the old agent' (-not (Alive $oldIcon)) $null
    Check 'the new agent runs its own icon, which says 9.0.2' (WaitFor { $s = TrayState; (Alive (TrayPID)) -and (TrayPID) -ne $oldIcon -and $s -and $s.state.update.current -eq '9.0.2' } 20) (AgentLog)
    $s = TrayState
    Check 'its state: up to date and able to update itself' ($s -and $s.state.update.can -and -not $s.state.update.newer) ($s | ConvertTo-Json -Depth 6)

    Write-Output '== the new version dies just after it came up: back to the old one'
    New-Item -ItemType File -Path (Join-Path $files 'crash-9.0.3') | Out-Null
    $oldIcon = TrayPID
    Update '9.0.3'
    $p = Progress
    Check 'the update is rolled back' ($p -and $p.state -eq 'rolled-back') (UpdateDetail)
    Check 'the old agent runs again' (WaitFor { Running } 30) (UpdateDetail)
    Check 'it is the old version' ((@(& $uexe version)[0]) -eq 'askorus-agent 9.0.2') $null
    Check 'and so is its icon' (WaitFor { $s = TrayState; (Alive (TrayPID)) -and $s -and $s.state.update.current -eq '9.0.2' -and (TrayPID) -ne $oldIcon } 20) (AgentLog)
    Remove-Item -Force (Join-Path $files 'crash-9.0.3')

    Write-Output '== shutdown ends the icon with the agent'
    $icon = TrayPID
    $out = & $uexe shutdown 2>&1 | ForEach-Object { "$_" }
    Check 'shutdown stops the agent' (WaitFor { -not (Running) } 20) $out
    Check 'the icon ended when the agent''s pipe closed' (WaitFor { -not (Alive $icon) } 10) $null
    $ended = Join-Path $trayDir 'ended'
    Check 'it saw the pipe end (it did not have to be killed)' ((Test-Path $ended) -and ((Get-Content -Raw $ended).Trim() -eq "$icon")) $null

    Write-Output '== Quit in the icon turns the agent off'
    $out = & $uexe start 2>&1 | ForEach-Object { "$_" }
    Check 'the agent starts again' (WaitFor { Running } 20) $out
    Check 'with its icon' (NewChild $icon) (AgentLog)
    $icon = TrayPID
    Send '{"do":"quit"}'
    Check 'the agent stops' (WaitFor { -not (Running) } 20) (AgentLog)
    Check 'and its icon' (WaitFor { -not (Alive $icon) } 10) $null
} finally {
    if (Test-Path $uexe) { & $uexe shutdown 2>&1 | Out-Null }
    $tp = TrayPID
    if (Alive $tp) { Stop-Process -Id $tp -Force -ErrorAction SilentlyContinue }
    foreach ($k in $saved.Keys) { [Environment]::SetEnvironmentVariable($k, $saved[$k]) }
    Check 'the Run key is as it was' ((RunKey) -eq $runBefore) $null
    if ($Keep) { Write-Output "kept: $T" } else { Start-Sleep -Milliseconds 500; Remove-Item -Recurse -Force $T -ErrorAction SilentlyContinue }
}
if ($failed.Count -eq 0) { Write-Output 'ALL PASSED'; exit 0 }
Write-Output ("FAILED: " + $failed.Count)
exit 1
