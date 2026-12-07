# Makes the Windows resources of the agent: the manifest and the icon of
# askorus-agent.exe (#59, decision Q in docs/phase1-plan.md section 29).
#
#   scripts\make-winres.ps1                 agent\winres -> the .syso files
#   scripts\make-winres.ps1 -Resvg <exe>    first the icon from the brand SVG
#
# It writes agent\cmd\askorus-agent\rsrc_windows_{amd64,arm64}.syso, which
# go build links into the Windows agent only (the file names carry the OS
# and the CPU). The .syso files are committed: a release is built from a
# clean copy of the commit (release.ps1, #48), so nothing is made at build
# time. Run this after changing anything in agent\winres and commit the
# result; the cmd/askorus-agent tests fail while the .syso files are older
# than agent\winres.
#
# The tool is tc-hib/go-winres at a fixed version, run with `go run` and
# never added to the agent's go.mod; Go checks its module sums as usual. It
# is pure Go (no cgo, no windres) and puts no path or user name in the
# files.
#
# -Resvg is a resvg.exe (https://github.com/linebender/resvg). With it, the
# icon agent\winres\askorus-agent.ico is drawn again from the app icon
# docs\brand\icon\askorus-icon.svg, one PNG per size.

param([string]$Resvg)

$ErrorActionPreference = 'Stop'
$goWinres = 'github.com/tc-hib/go-winres@v0.3.3'
$root = Split-Path -Parent $PSScriptRoot
$res = Join-Path $root 'agent\winres'
$out = Join-Path $root 'agent\cmd\askorus-agent'
$ico = Join-Path $res 'askorus-agent.ico'

# The sizes Windows asks for: 100% to 250% of the small icon, the big ones
# and the 256 of a large view.
$sizes = @(16, 20, 24, 32, 40, 48, 64, 256)

function Write-Ico([string]$svg, [string]$to) {
  $tmp = Join-Path ([System.IO.Path]::GetTempPath()) ('askorus-winres-' + [guid]::NewGuid().ToString('N'))
  New-Item -ItemType Directory -Path $tmp | Out-Null
  try {
    $images = @()
    foreach ($s in $sizes) {
      $png = Join-Path $tmp "$s.png"
      & $Resvg -w $s -h $s $svg $png
      if ($LASTEXITCODE -ne 0) { throw "resvg failed at $s px" }
      $images += , [System.IO.File]::ReadAllBytes($png)
    }
    # ICO: a 6-byte header, a 16-byte entry per image, then the images
    # (PNG, which Windows reads at every size since Vista).
    $ms = New-Object System.IO.MemoryStream
    $w = New-Object System.IO.BinaryWriter($ms)
    $w.Write([uint16]0); $w.Write([uint16]1); $w.Write([uint16]$sizes.Count)
    $offset = 6 + 16 * $sizes.Count
    for ($i = 0; $i -lt $sizes.Count; $i++) {
      $s = $sizes[$i]; $n = $images[$i].Length
      $side = if ($s -ge 256) { 0 } else { $s }
      $w.Write([byte]$side); $w.Write([byte]$side); $w.Write([byte]0); $w.Write([byte]0)
      $w.Write([uint16]1); $w.Write([uint16]32); $w.Write([uint32]$n); $w.Write([uint32]$offset)
      $offset += $n
    }
    foreach ($b in $images) { $w.Write($b) }
    $w.Flush()
    [System.IO.File]::WriteAllBytes($to, $ms.ToArray())
  } finally {
    Remove-Item -Recurse -Force $tmp
  }
}

if ($Resvg) {
  if (-not (Test-Path $Resvg)) { throw "no resvg at $Resvg" }
  Write-Ico (Join-Path $root 'docs\brand\icon\askorus-icon.svg') $ico
  Write-Output "icon: $ico"
}
if (-not (Test-Path $ico)) { throw "no icon at $ico" }

# go run builds the tool for this PC, whatever GOOS and GOARCH say; the
# targets are given with --arch.
$keep = @{ GOOS = $env:GOOS; GOARCH = $env:GOARCH; CGO_ENABLED = $env:CGO_ENABLED }
$env:GOOS = ''; $env:GOARCH = ''; $env:CGO_ENABLED = '0'
Push-Location $res
try {
  & go run $goWinres make --in winres.json --arch amd64,arm64 --out (Join-Path $out 'rsrc')
  if ($LASTEXITCODE -ne 0) { throw 'go-winres failed' }
} finally {
  Pop-Location
  foreach ($k in $keep.Keys) { Set-Item "env:$k" $keep[$k] }
}
Get-ChildItem (Join-Path $out 'rsrc_windows_*.syso') | ForEach-Object { "{0}  {1} bytes" -f $_.Name, $_.Length }
