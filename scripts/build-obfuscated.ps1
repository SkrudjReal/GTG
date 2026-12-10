param(
    [string]$OutDir = "",
    [switch]$NoHarden
)

$ErrorActionPreference = "Stop"
$root = Split-Path -Parent $PSScriptRoot
$out = if ($OutDir) { $OutDir } else { Join-Path $root "dist" }
if (-not (Get-Command garble -ErrorAction SilentlyContinue)) {
  Write-Error "garble not found; install with: go install mvdan.cc/garble@latest"
}
New-Item -ItemType Directory -Force -Path $out | Out-Null
Set-Location $root
garble -literals -tiny build -trimpath -o (Join-Path $out "gtg-live.exe") .\cmd\gtg-live
if ($LASTEXITCODE -ne 0) { throw "garble build failed for gtg-live (exit $LASTEXITCODE)" }
if (Test-Path .\cmd\gtg) {
  garble -literals -tiny build -trimpath -o (Join-Path $out "gtg.exe") .\cmd\gtg
  if ($LASTEXITCODE -ne 0) { throw "garble build failed for gtg (exit $LASTEXITCODE)" }
}
if ((-not $NoHarden) -and ($env:GTG_BLA_HARDEN -ne '0')) {
  & (Join-Path $root "scripts\harden-bla.ps1") -TargetDir $out
}
Get-ChildItem $out
