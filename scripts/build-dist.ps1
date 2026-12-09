$ErrorActionPreference = 'Stop'
$root = git rev-parse --show-toplevel
Set-Location $root
$targets = if ($env:TARGETS) { $env:TARGETS -split '\s+' } else { @('linux/amd64', 'linux/386', 'windows/amd64') }
$out = 'dist'
if (Test-Path $out) { Remove-Item -Recurse -Force $out }
New-Item -ItemType Directory -Force $out | Out-Null
foreach ($target in $targets) {
    $parts = $target -split '/'
    $goos = $parts[0]; $goarch = $parts[1]
    $ext = if ($goos -eq 'windows') { '.exe' } else { '' }
    foreach ($cmd in @('gtg', 'gtg-live')) {
        $name = Join-Path $out "$cmd-$goos-$goarch$ext"
        Write-Host "building $name"
        $env:CGO_ENABLED = '0'
        $env:GOOS = $goos
        $env:GOARCH = $goarch
        go build -trimpath -ldflags='-s -w' -o $name "./cmd/$cmd"
    }
}
Remove-Item Env:CGO_ENABLED, Env:GOOS, Env:GOARCH -ErrorAction SilentlyContinue
Push-Location $out
Get-ChildItem -File | Where-Object { $_.Name -ne 'SHA256SUMS' } | ForEach-Object {
    $h = (Get-FileHash -Algorithm SHA256 $_.FullName).Hash.ToLower()
    "$h  $($_.Name)"
} | Set-Content -NoNewline:$false SHA256SUMS
Pop-Location
Write-Host "done: $out"
