# Tests the update from an agent before 0.7.0 to this build on Windows
# (#88 review, third round). An agent before 0.7.0 updates under the lock
# in its agent folder alone and hands that one to the new program; this
# build's changes to the install take the install's lock and that one. It
# builds the agent of tag v0.6.7 (from `git archive`, with that tag's
# update test seams) and this build as 9.2.0, installs 0.6.7 and runs it,
# and presses the phone's button twice:
#   1. 9.2.0 ends just after it came up: the update goes back, 0.6.7 runs,
#      and no Start menu shortcut, marker or Settings > Apps entry is left.
#   2. 9.2.0 stays up: the update is done, and the shortcut, the marker
#      and the entry say 9.2.0.
# Both times both locks are free at the end.
# Nothing of the real install is touched: the install place (LOCALAPPDATA),
# the agent folder (ASKORUS_AGENT_DIR, with a port of its own), the Start
# menu (ASKORUS_TEST_START_MENU) and the registry (ASKORUS_TEST_REG_ROOT, a
# key under HKCU\Software\Askorus-test) are the test's own. The agents run
# without their Tailscale node (ASKORUS_TEST_NO_TAILNET): no sign-in, no
# phone can reach them. The release is signed by a throwaway key and read
# from a folder (scripts\testdata\update-seams.go.txt). The real Run key,
# PATH and uninstall entry are checked to be as they were.
# Exit code 0 only if all pass.
#   powershell -NoProfile -File scripts\test-update-old.ps1 [-Keep]
# Keep this file ASCII: Windows PowerShell 5.1 reads scripts without a BOM
# as the ANSI code page.
param([switch]$Keep)
$ErrorActionPreference = 'Stop'
$root = Split-Path -Parent $PSScriptRoot
$agentSrc = Join-Path $root 'agent'
$oldTag = 'v0.6.7'
$oldVersion = '0.6.7'
$newVersion = '9.2.0'
$T = Join-Path ([IO.Path]::GetTempPath()) ('askorus-update-old-test-' + [Guid]::NewGuid().ToString('N').Substring(0, 8))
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

# The real Run key's values, PATH and uninstall entry (read only).
function RealKeys() {
    $k = Get-ItemProperty -Path 'HKCU:\Software\Microsoft\Windows\CurrentVersion\Run' -ErrorAction SilentlyContinue
    $run = ''
    if ($k) { $run = (($k.PSObject.Properties | Where-Object { $_.Name -notlike 'PS*' } | ForEach-Object { $_.Name + '=' + $_.Value }) -join '|') }
    $entry = Test-Path 'HKCU:\Software\Microsoft\Windows\CurrentVersion\Uninstall\Askorus'
    $p = (Get-ItemProperty -Path 'HKCU:\Environment' -Name Path -ErrorAction SilentlyContinue).Path
    return "$run#$entry#$p"
}

$port = 20797 + (Get-Random -Maximum 1000)
$agentDir = Join-Path $T 'agent'
$files = Join-Path $agentDir 'test-update'
$up = Join-Path $T 'up'
$oldSrc = Join-Path $T 'old'
$lad = Join-Path $T 'localappdata'
$menu = Join-Path $T 'startmenu'
$folder = Join-Path $lad 'Programs\Askorus'
$uexe = Join-Path $folder 'askorus-agent.exe'
$reg = 'Software\Askorus-test\it-' + [Guid]::NewGuid().ToString('N').Substring(0, 8)
$regEntry = "HKCU:\$reg\Software\Microsoft\Windows\CurrentVersion\Uninstall\Askorus"
$link = Join-Path $menu 'Askorus.lnk'
$marker = Join-Path $folder 'askorus-shell.txt'
$installLock = Join-Path $lad 'Askorus\install-lock\update.lock'
$dirLock = Join-Path $agentDir 'update.lock'
New-Item -ItemType Directory -Path $agentDir, (Join-Path $T 'ask'), $up, $oldSrc, $folder | Out-Null
$cfg = @{ port = $port; folders = @(); ask = @{ folder = (Join-Path $T 'ask') } } | ConvertTo-Json
[IO.File]::WriteAllText((Join-Path $agentDir 'agent.json'), $cfg, (New-Object Text.UTF8Encoding $false))
$realBefore = RealKeys

function Running() {
    if (-not (Test-Path $uexe)) { return $false }
    return (@(& $uexe status)[0] -eq 'running')
}
function Version() { return (@(& $uexe version)[0]) }
function Progress() {
    $p = Join-Path $agentDir 'update-progress.json'
    if (-not (Test-Path $p)) { return $null }
    try { return ([IO.File]::ReadAllText($p) | ConvertFrom-Json) } catch { return $null }
}
function Detail() {
    $d = @()
    $p = Join-Path $agentDir 'update-progress.json'
    if (Test-Path $p) { $d += Get-Content $p }
    foreach ($o in 'logs\update.out', 'logs\agent.log') {
        $f = Join-Path $agentDir $o
        if (Test-Path $f) { $d += Get-Content $f -Tail 6 }
    }
    return $d
}
function EntryVersion() {
    $k = Get-ItemProperty -Path $regEntry -Name DisplayVersion -ErrorAction SilentlyContinue
    if (-not $k) { return $null }
    return $k.DisplayVersion
}
# Press: the phone's button for the new version, and the wait for the
# update's end.
function Press() {
    Remove-Item -Force -ErrorAction SilentlyContinue (Join-Path $agentDir 'update.json'), (Join-Path $agentDir 'update-progress.json')
    [IO.File]::WriteAllText((Join-Path $files 'press'), $newVersion, (New-Object Text.UTF8Encoding $false))
    [void](WaitFor { $p = Progress; $p -and $p.to -eq $newVersion -and (@('done', 'rolled-back', 'failed', 'not-taken') -contains $p.state) } 180)
}
function StartOld() {
    $script:oldProc = Start-Process -FilePath $uexe -ArgumentList 'serve' -WindowStyle Hidden -PassThru
    return (WaitFor { Running } 30)
}

$saved = @{}
foreach ($k in 'ASKORUS_AGENT_DIR', 'ASKORUS_TEST_NO_TAILNET', 'ASKORUS_TEST_TRAY', 'LOCALAPPDATA',
    'ASKORUS_TEST_REG_ROOT', 'ASKORUS_TEST_START_MENU', 'CGO_ENABLED') {
    $saved[$k] = [Environment]::GetEnvironmentVariable($k)
}
try {
    Write-Output "== build $oldVersion (tag $oldTag) and this build as $newVersion"
    $env:CGO_ENABLED = '0'
    $built = $true
    $zip = Join-Path $T 'old.zip'
    $ErrorActionPreference = 'Continue'
    try { $out = & git -C $root archive -o $zip $oldTag agent scripts/testdata/update-seams.go.txt 2>&1 } finally { $ErrorActionPreference = 'Stop' }
    if ($LASTEXITCODE -ne 0) { $built = $false; $out | ForEach-Object { "        $_" } }
    if ($built) {
        Expand-Archive -Path $zip -DestinationPath $oldSrc
        # That tag's seams were for Linux and macOS: the same file, built on
        # Windows too.
        $seams = Join-Path $oldSrc 'scripts\testdata\update-seams.go.txt'
        $text = [IO.File]::ReadAllText($seams).Replace('//go:build linux || darwin', '//go:build linux || darwin || windows')
        [IO.File]::WriteAllText($seams, $text, (New-Object Text.UTF8Encoding $false))
        $overlays = @{
            old = @{ src = (Join-Path $oldSrc 'agent'); seams = $seams; flags = "-X main.version=$oldVersion" }
            new = @{ src = $agentSrc; seams = (Join-Path $root 'scripts\testdata\update-seams.go.txt'); flags = "-X main.version=$newVersion -X main.official=1 -X main.testSeams=1" }
        }
        foreach ($name in 'old', 'new') {
            $o = $overlays[$name]
            $json = @{ Replace = @{ (Join-Path $o.src 'cmd\askorus-agent\zz_update_seams_test_build.go') = $o.seams } } | ConvertTo-Json
            $oj = Join-Path $up "$name-overlay.json"
            [IO.File]::WriteAllText($oj, $json, (New-Object Text.UTF8Encoding $false))
            Push-Location $o.src
            $ErrorActionPreference = 'Continue'
            try {
                $out = & go build -trimpath -overlay $oj -tags ts_omit_peerapiserver,ts_omit_c2n,ts_omit_logtail -ldflags $o.flags -o (Join-Path $up "$name.exe") ./cmd/askorus-agent 2>&1
                if ($LASTEXITCODE -ne 0) { $built = $false; $out | ForEach-Object { "        $_" } }
            } finally { $ErrorActionPreference = 'Stop'; Pop-Location }
        }
    }
    Check 'both build' $built $null
    if (-not $built) { throw 'the agents did not build' }
    Check "the old one says $oldVersion" ((@(& (Join-Path $up 'old.exe') version)[0]) -eq "askorus-agent $oldVersion") $null

    # Only the test agents see these.
    $env:ASKORUS_AGENT_DIR = $agentDir
    $env:ASKORUS_TEST_NO_TAILNET = '1'
    $env:ASKORUS_TEST_TRAY = 'headless'
    $env:LOCALAPPDATA = $lad
    $env:ASKORUS_TEST_REG_ROOT = $reg
    $env:ASKORUS_TEST_START_MENU = $menu
    Copy-Item (Join-Path $up 'old.exe') $uexe
    & (Join-Path $up 'new.exe') test-release $files $newVersion (Join-Path $up 'new.exe')
    if ($LASTEXITCODE -ne 0) { throw 'test-release failed' }

    Write-Output "== $oldVersion runs; $newVersion does not stay up: the update goes back"
    Check "$oldVersion runs" (StartOld) (Detail)
    New-Item -ItemType File -Path (Join-Path $files "crash-$newVersion") | Out-Null
    Press
    $p = Progress
    Check 'it went back' ($p -and $p.state -eq 'rolled-back') (Detail)
    Check "$oldVersion is in place and runs again" ((WaitFor { Running } 30) -and ((Version) -eq "askorus-agent $oldVersion")) (Detail)
    Check 'no Settings > Apps entry is left' (-not (Test-Path $regEntry)) (EntryVersion)
    Check 'no Start menu shortcut is left' (-not (Test-Path $link)) $null
    Check 'no marker is left' (-not (Test-Path $marker)) $null
    Check 'both locks are free' ((WaitFor { -not (Test-Path $installLock) -and -not (Test-Path $dirLock) } 10)) $null
    Remove-Item -Force (Join-Path $files "crash-$newVersion")

    Write-Output "== $newVersion stays up: the update is done"
    Press
    $p = Progress
    Check 'it is done' ($p -and $p.state -eq 'done') (Detail)
    Check "$newVersion is in place and runs" ((WaitFor { Running } 30) -and ((Version) -eq "askorus-agent $newVersion")) (Detail)
    Check "the entry says $newVersion" ((WaitFor { (EntryVersion) -eq $newVersion } 15)) (EntryVersion)
    Check 'the Start menu shortcut is there' (Test-Path $link) $null
    Check "the marker says $newVersion" ((Test-Path $marker) -and ((Get-Content -Raw $marker).Trim() -eq $newVersion)) $null
    Check 'both locks are free' ((WaitFor { -not (Test-Path $installLock) -and -not (Test-Path $dirLock) } 10)) $null
} finally {
    if (Test-Path $uexe) { & $uexe shutdown 2>&1 | Out-Null }
    if ($oldProc -and -not $oldProc.HasExited) { Stop-Process -Id $oldProc.Id -Force -ErrorAction SilentlyContinue }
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
