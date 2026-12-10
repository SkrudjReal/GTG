param(
    [switch]$NoHarden
)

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
        garble -literals build -trimpath -ldflags='-s -w' -o $name "./cmd/$cmd"
        if ($LASTEXITCODE -ne 0) { throw "garble build failed for $name (exit $LASTEXITCODE)" }
    }
}
Remove-Item Env:CGO_ENABLED, Env:GOOS, Env:GOARCH -ErrorAction SilentlyContinue
if ((-not $NoHarden) -and ($env:GTG_BLA_HARDEN -ne '0')) {
    & (Join-Path $root 'scripts\harden-bla.ps1') -TargetDir $out
}
Push-Location $out
$sha = [System.Security.Cryptography.SHA256]::Create()
try {
    Get-ChildItem -File | Where-Object { $_.Name -ne 'SHA256SUMS' } | Sort-Object Name | ForEach-Object {
        $fs = [System.IO.File]::OpenRead($_.FullName)
        try {
            $hashBytes = $sha.ComputeHash($fs)
        } finally {
            $fs.Dispose()
        }
        $h = ([System.BitConverter]::ToString($hashBytes)).Replace('-', '').ToLowerInvariant()
        "$h  $($_.Name)"
    } | Set-Content -NoNewline:$false SHA256SUMS
} finally {
    $sha.Dispose()
}
Pop-Location
Write-Host "done: $out"
