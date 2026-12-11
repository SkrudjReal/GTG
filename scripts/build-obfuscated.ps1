param(
    [string]$OutDir = "",
    [switch]$NoHarden
)

$ErrorActionPreference = "Stop"
$root = Split-Path -Parent $PSScriptRoot
$out = if ($OutDir) { $OutDir } else { Join-Path $root "dist" }
if (-not (Get-Command garble -ErrorAction SilentlyContinue)) {
  Write-Error "garble not found; install with: go install mvdan.cc/garble@v0.18.0"
}
New-Item -ItemType Directory -Force -Path $out | Out-Null
Set-Location $root
$env:CGO_ENABLED = '0'
$env:GOTOOLCHAIN = 'local'
try {
  garble -literals build -trimpath -ldflags='-s -w' -o (Join-Path $out "gtg-live.exe") .\cmd\gtg-live
  if ($LASTEXITCODE -ne 0) { throw "garble build failed for gtg-live (exit $LASTEXITCODE)" }
  if (Test-Path .\cmd\gtg) {
    garble -literals build -trimpath -ldflags='-s -w' -o (Join-Path $out "gtg.exe") .\cmd\gtg
    if ($LASTEXITCODE -ne 0) { throw "garble build failed for gtg (exit $LASTEXITCODE)" }
  }
} finally {
  Remove-Item Env:CGO_ENABLED, Env:GOTOOLCHAIN -ErrorAction SilentlyContinue
}
if ((-not $NoHarden) -and ($env:GTG_BLA_HARDEN -ne '0')) {
  & (Join-Path $root "scripts\harden-bla.ps1") -TargetDir $out
}
Get-ChildItem $out
