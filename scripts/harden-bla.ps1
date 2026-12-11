param(
    [string]$TargetDir = 'dist',
    [string]$Intensity = $(if ($env:GTG_BLA_INTENSITY) { $env:GTG_BLA_INTENSITY } else { 'bankrupt' }),
    [string]$BlaVersion = $(if ($env:GTG_BLA_VERSION) { $env:GTG_BLA_VERSION } else { '3.9.1' }),
    [string]$Seed = $env:GTG_BLA_SEED,
    [switch]$NoVerify,
    [switch]$NoMask,
    [switch]$DryRun
)

$ErrorActionPreference = 'Stop'

if ($Intensity -notin @('stealth', 'balanced', 'maximum', 'bankrupt')) {
    throw "harden-bla: invalid intensity '$Intensity' (expected stealth|balanced|maximum|bankrupt)"
}

if (-not (Test-Path -LiteralPath $TargetDir -PathType Container)) {
    throw "harden-bla: target directory '$TargetDir' not found"
}

$nodeCmd = Get-Command node -ErrorAction SilentlyContinue
$npxCmd = Get-Command npx -ErrorAction SilentlyContinue
if (-not $nodeCmd -or -not $npxCmd) {
    throw "harden-bla: node (>=22) and npx are required for default BLA hardening (pass -NoHarden or set GTG_BLA_HARDEN=0 to skip)"
}

$nodeVerRaw = ((& node -v 2>$null) | Out-String).Trim()
$nodeMajor = 0
if ($nodeVerRaw -match '^v?(\d+)\.') {
    $nodeMajor = [int]$Matches[1]
}
if ($nodeMajor -lt 22) {
    throw "harden-bla: Node.js >= 22 is required for bla-agents (found '$nodeVerRaw'; pass -NoHarden or set GTG_BLA_HARDEN=0 to skip)"
}

$verifyEnabled = (-not $NoVerify) -and ($env:GTG_BLA_VERIFY -ne '0')
$maskEnabled = (-not $NoMask) -and ($env:GTG_BLA_MASK -ne '0')
$dryRunEnabled = $DryRun -or ($env:GTG_BLA_DRY_RUN -eq '1')
$maskScript = Join-Path $PSScriptRoot 'mask-bla.mjs'

$skipExt = @('.sha256', '.json', '.txt', '.md', '.sig', '.asc')
$binaries = Get-ChildItem -LiteralPath $TargetDir -File | Where-Object {
    $_.Name -ne 'SHA256SUMS' -and ($skipExt -notcontains $_.Extension.ToLowerInvariant())
}

if (-not $binaries -or $binaries.Count -eq 0) {
    throw "harden-bla: no compiled binaries found in '$TargetDir'"
}

foreach ($bin in $binaries) {
    if ($dryRunEnabled) {
        Write-Host "harden-bla [dry-run]: $($bin.FullName) (bla-agents@$BlaVersion, intensity=$Intensity)"
        continue
    }
    Write-Host "hardening $($bin.Name) (bla-agents@$BlaVersion, intensity=$Intensity)"
    $protectArgs = @('-y', "bla-agents@$BlaVersion", 'protect', $bin.FullName, '--in-place', '--intensity', $Intensity)
    if ($Seed) {
        $protectArgs += @('--seed', $Seed)
    }
    & npx @protectArgs | Out-Null
    if ($LASTEXITCODE -ne 0) {
        throw "harden-bla: bla protect failed for $($bin.Name) with exit code $LASTEXITCODE"
    }
    if ($verifyEnabled) {
        & npx -y "bla-agents@$BlaVersion" verify $bin.FullName | Out-Null
        if ($LASTEXITCODE -ne 0) {
            throw "harden-bla: bla verify failed for $($bin.Name) with exit code $LASTEXITCODE"
        }
    }
    if ($maskEnabled) {
        & node $maskScript $bin.FullName
        if ($LASTEXITCODE -ne 0) {
            throw "harden-bla: mask-bla failed for $($bin.Name) with exit code $LASTEXITCODE"
        }
    }
}

Write-Host "harden-bla: processed $($binaries.Count) binary artifact(s) in $TargetDir"
