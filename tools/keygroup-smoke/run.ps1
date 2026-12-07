#Requires -Version 5.1
[CmdletBinding()]
param(
    [Parameter(Mandatory)][string]$Baseline,
    [string]$Binary,
    [switch]$BaselineOnly,
    [string]$GoExe = (Join-Path $env:USERPROFILE 'go/pkg/mod/golang.org/toolchain@v0.0.1-go1.27.4.windows-amd64/bin/go.exe')
)
$ErrorActionPreference = 'Stop'
$pipe = 'npipe:////./pipe/dockerDesktopLinuxEngine'
$nonce = [guid]::NewGuid().ToString('N')
$owned = [Collections.Generic.List[string]]::new()
$work = Join-Path ([IO.Path]::GetTempPath()) "sub2api-keygroup-smoke-$nonce"
$checked = 0

function DockerLocal {
    & docker --host $pipe @args
    if ($LASTEXITCODE -ne 0) { throw "docker $($args[0]) failed (exit $LASTEXITCODE)" }
}
function NewFixtureContainer([string]$name, [string[]]$options) {
    $id = DockerLocal create --name "sub2api-keygroup-$name-$nonce" --label "keygroupsmoke=$nonce" @options
    if ($id -notmatch '^[0-9a-f]{64}$') { throw 'Did not receive owned container id' }
    $owned.Add($id)
    return $id
}
function NewApp([string]$slot, [string]$src, [string]$expectedSHA) {
    if ($expectedSHA -notmatch '^[0-9a-f]{64}$') { throw 'Expected binary digest missing' }
    # Check inside the disposable container on every boot, not just before docker cp.
    $boot = "chmod 700 /tmp/sub2api; echo '$expectedSHA  /tmp/sub2api' | sha256sum -c --status -; exec /tmp/sub2api"
    $id = NewFixtureContainer $slot @('--pull=never', "--network=container:$pg", '-e','DATA_DIR=/tmp', '-e','HTTP_PROXY=', '-e','HTTPS_PROXY=', '-e','ALL_PROXY=', '-e','NO_PROXY=*', '-w','/tmp','debian:bookworm-slim','sh','-ec',$boot)
    DockerLocal cp $src "${id}:/tmp/sub2api"
    DockerLocal cp (Join-Path $PSScriptRoot 'config.yaml') "${id}:/tmp/config.yaml"
    DockerLocal cp (Join-Path $PSScriptRoot 'model_pricing.json') "${id}:/tmp/model_pricing.json"
    return $id
}
function Invoke-Driver([string]$stage) {
    DockerLocal exec $pg /tmp/keygroup-smoke $stage | ForEach-Object {
        if ($_ -match '^PASS ') { $script:checked++ }
        Write-Host $_
    }
}
function StartApp([string]$id) {
    $null = DockerLocal start $id
    try { Invoke-Driver ready } catch {
        $state = DockerLocal inspect --format '{{.State.Status}}/{{.State.ExitCode}}' $id
        Write-Host "Owned app state: $state. Raw application logs are not exported."
        # Expose startup diagnostics only, not credential-bearing application logs.
        $lines = & docker --host $pipe logs --tail 160 $id 2>&1
        foreach ($line in $lines) {
            if ([string]$line -match '(Failed to (load config|initialize application|initialize logger)|validate config after secret bootstrap)') {
                $msg = ([string]$line) -replace '(?i)(password|secret|token|key)\s*[=:]\s*[^\s,]+','$1=[redacted]'
                Write-Host $msg.Substring(0, [Math]::Min(450,$msg.Length))
            }
        }
        throw
    }
}
function StopApp([string]$id) {
    $null = DockerLocal stop --time 35 $id
    $status = DockerLocal inspect --format '{{.State.ExitCode}}' $id
    if ($status -ne '0') { throw "App failed to drain cleanly (exit $status)" }
    # Only the freshly created, non-published Redis for THIS run exists on this namespace.
    if ((DockerLocal exec $redis redis-cli -h 127.0.0.1 FLUSHDB) -ne 'OK') { throw 'Cold Redis reset failed' }
}
function GetFixtureBinary([string]$path) {
    if (-not $path) { throw 'Supply -Binary and -Baseline, or -BaselineOnly and -Baseline' }
    $f = Get-Item -LiteralPath $path -ErrorAction Stop
    if ($f.PSIsContainer -or $f.Length -lt 4096) { throw 'Expected a regular Linux app binary' }
    return $f.FullName
}
$baselinePath = GetFixtureBinary $Baseline
if (!$BaselineOnly) { $binaryPath = GetFixtureBinary $Binary }
if (Test-Path -LiteralPath $work) { throw 'Refusing occupied temporary directory' }
$null = New-Item -ItemType Directory -Path $work
try {
    # No module or toolchain downloads, no project build or credential environment required.
    $settings = @{GOENV='off';GO111MODULE='off';GOWORK='off';GOPROXY='off';GONOPROXY='none';GOSUMDB='off';GOVCS='*:off';GOTOOLCHAIN='local';GOTELEMETRY='off';GOOS='linux';GOARCH='amd64';CGO_ENABLED='0';GOFLAGS=''}
    $prior = @{}
    foreach ($name in $settings.Keys) { $prior[$name]=[Environment]::GetEnvironmentVariable($name); [Environment]::SetEnvironmentVariable($name,$settings[$name]) }
    try {
        & $GoExe -C $PSScriptRoot build -trimpath -buildvcs=false -o (Join-Path $work 'driver') .
        if ($LASTEXITCODE) { throw 'Offline fixture driver build failed' }
    } finally { foreach ($name in $prior.Keys) { [Environment]::SetEnvironmentVariable($name,$prior[$name]) } }
    $baseHash = (Get-FileHash -Algorithm SHA256 -LiteralPath $baselinePath).Hash.ToLowerInvariant()
    Write-Host "baseline sha256=$baseHash"
    if (!$BaselineOnly) {
        $candidateHash = (Get-FileHash -Algorithm SHA256 -LiteralPath $binaryPath).Hash.ToLowerInvariant()
        Write-Host "candidate sha256=$candidateHash"
    }
    $pg = NewFixtureContainer 'pg' @('--pull=never','--network=none','--dns=127.0.0.1','--tmpfs','/var/lib/postgresql/data:rw,size=512m', '-e','POSTGRES_USER=keygroup_smoke','-e','POSTGRES_DB=keygroup_smoke','-e','POSTGRES_HOST_AUTH_METHOD=trust','-e','KEYGROUP_SMOKE_FIXTURE=1','postgres:16-alpine','-c','listen_addresses=127.0.0.1')
    $null = DockerLocal start $pg
    DockerLocal cp (Join-Path $work 'driver') "${pg}:/tmp/keygroup-smoke"
    $null = DockerLocal exec $pg chmod 700 /tmp/keygroup-smoke
    $redis = NewFixtureContainer 'redis' @('--pull=never',"--network=container:$pg",'redis:7.2','redis-server','--bind','127.0.0.1','--appendonly','no')
    $null = DockerLocal start $redis
    Invoke-Driver ready-db
    if ((DockerLocal exec $redis redis-cli -h 127.0.0.1 PING) -ne 'PONG') { throw 'Redis not ready' }
    $base = NewApp 'baseline' $baselinePath $baseHash
    StartApp $base # Actual baseline migrations create the schema.
    Invoke-Driver seed
    StopApp $base
    StartApp $base # Eliminate pre-seed scheduling snapshots.
    Invoke-Driver baseline
    StopApp $base
    if (!$BaselineOnly) {
        $candidate = NewApp 'candidate' $binaryPath $candidateHash
        StartApp $candidate # The app upgrades the pre-existing disposable DB.
        Invoke-Driver prepare
        StopApp $candidate
        StartApp $candidate # Cold auth, catalog and scheduling caches on persisted DB.
        Invoke-Driver exercise
        StopApp $candidate
        Invoke-Driver ledger
        StartApp $base # Real binary rollback on the migrated DB; no down-migration or restore.
        Invoke-Driver rollback
        StopApp $base
        Invoke-Driver final-ledger
    }
} catch {
    Write-Host "STOPPED after $checked passed checkpoints"
    throw
} finally {
    $cleanupErrors = @()
    for ($i=$owned.Count-1; $i -ge 0; $i--) {
        try {
            $id=$owned[$i]
            $label = DockerLocal inspect --format '{{.Config.Labels.keygroupsmoke}}' $id
            if ($label -ne $nonce) { throw 'ownership label changed' }
            $null = DockerLocal rm -fv $id
        } catch { $cleanupErrors += "container $id : $_" }
    }
    $resolved = (Resolve-Path -LiteralPath $work).Path
    if ($resolved -ne [IO.Path]::GetFullPath($work) -or (Split-Path $resolved -Leaf) -ne "sub2api-keygroup-smoke-$nonce") { throw 'Refusing unexpected cleanup path' }
    Remove-Item -LiteralPath $resolved -Recurse -Force
    if ($cleanupErrors.Count) { throw ($cleanupErrors -join '; ') }
    Write-Host "CLEANUP removed $($owned.Count) owned containers/volumes and ephemeral driver"
}
Write-Host "RESULT $checked passed; 0 failed"
