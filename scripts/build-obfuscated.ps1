$ErrorActionPreference = "Stop"
$root = Split-Path -Parent $PSScriptRoot
$out = if ($args.Count -ge 1) { $args[0] } else { Join-Path $root "dist" }
if (-not (Get-Command garble -ErrorAction SilentlyContinue)) {
  Write-Error "garble not found; install with: go install mvdan.cc/garble@latest"
}
New-Item -ItemType Directory -Force -Path $out | Out-Null
Set-Location $root
garble -literals -tiny build -trimpath -o (Join-Path $out "gtg-live.exe") .\cmd\gtg-live
if (Test-Path .\cmd\gtg) {
  garble -literals -tiny build -trimpath -o (Join-Path $out "gtg.exe") .\cmd\gtg
}
Get-ChildItem $out
