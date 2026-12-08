# start-platform.ps1
# Starts docker-compose infra (if not already up), every backend service, and the
# frontend - each in its own separate, independent PowerShell window.
#
# Usage: powershell -File C:\Users\davit\.cursor\bdsplatform\start-platform.ps1

$repo = "C:\Users\davit\.cursor\bdsplatform"

# Plain array of objects - deliberately NOT a hashtable/[ordered]@{}, since
# PowerShell's OrderedDictionary indexer has repeatedly caused subtle bugs with
# integer keys (ambiguous positional-vs-key lookup). Arrays of objects have no
# such ambiguity.
$services = @(
    [PSCustomObject]@{ Port = 8081; Name = "auth" }
    [PSCustomObject]@{ Port = 8082; Name = "tenant" }
    [PSCustomObject]@{ Port = 8083; Name = "project" }
    [PSCustomObject]@{ Port = 8084; Name = "audit" }
    [PSCustomObject]@{ Port = 8085; Name = "cluster" }
    [PSCustomObject]@{ Port = 8086; Name = "deployment" }
    [PSCustomObject]@{ Port = 8087; Name = "secrets" }
    [PSCustomObject]@{ Port = 8088; Name = "domain" }
    [PSCustomObject]@{ Port = 8089; Name = "notification" }
    [PSCustomObject]@{ Port = 8090; Name = "provisioning" }
    [PSCustomObject]@{ Port = 8091; Name = "build" }
    [PSCustomObject]@{ Port = 8092; Name = "observability" }
)
$gateway = [PSCustomObject]@{ Port = 8080; Name = "gateway" }

Write-Host "=== BDS Platform: starting everything ===" -ForegroundColor Cyan

# --- 0. Refuse to start a service whose port is already occupied ---
# This is the single source of truth for how services are started (each one
# runs via `go run`, piping its own output into logs\<service>.log). If a
# port is already bound - e.g. by a manually-built debug binary from a prior
# troubleshooting session - starting a second process on it would either fail
# outright or, worse, silently leave two processes alive where only the
# stray one is actually answering traffic while nothing writes to the real
# log file anymore. Fail loudly instead and tell the operator exactly what
# to kill.
Write-Host ""
Write-Host "[0/4] Checking for stray processes already holding service ports..." -ForegroundColor Yellow
$allPorts = @($gateway) + $services
$blocked = @()
foreach ($s in $allPorts) {
    $conn = Get-NetTCPConnection -LocalPort $s.Port -State Listen -ErrorAction SilentlyContinue | Select-Object -First 1
    if ($conn) {
        $proc = Get-Process -Id $conn.OwningProcess -ErrorAction SilentlyContinue
        $procDesc = if ($proc) { "$($proc.ProcessName) (PID $($proc.Id), $($proc.Path))" } else { "PID $($conn.OwningProcess)" }
        Write-Host ("  :{0,-5} {1,-15} already held by {2}" -f $s.Port, $s.Name, $procDesc) -ForegroundColor Red
        $blocked += [PSCustomObject]@{ Name = $s.Name; Port = $s.Port; Process = $procDesc }
    }
}
if ($blocked.Count -gt 0) {
    Write-Host ""
    Write-Host "Refusing to start: the port(s) above are already in use by a process this" -ForegroundColor Red
    Write-Host "script did not start (most likely a manually-run debug binary from an" -ForegroundColor Red
    Write-Host "earlier troubleshooting session). Stop those processes first, e.g.:" -ForegroundColor Red
    foreach ($b in $blocked) {
        Write-Host ("  Stop-Process -Id <pid-for-{0}> -Force" -f $b.Name) -ForegroundColor Red
    }
    Write-Host "Then re-run this script so every service - and its logs\*.log file - comes" -ForegroundColor Red
    Write-Host "from the same, single startup path." -ForegroundColor Red
    exit 1
}
Write-Host "No stray processes found on any service port." -ForegroundColor Green

# --- 1. Infra ---
Write-Host ""
Write-Host "[1/4] Checking docker-compose infra..." -ForegroundColor Yellow
Push-Location $repo
$running = docker compose ps --status running -q 2>$null
if (-not $running) {
    Write-Host "Infra not running - starting it now..."
    docker compose up -d
    Start-Sleep -Seconds 5
} else {
    Write-Host "Infra already running."
}
Pop-Location

function Build-ServiceCommand {
    param([string]$repo, [string]$svc, [int]$port)
    $logFile = "$repo\logs\$svc.log"
    $lines = @(
        "`$host.ui.RawUI.WindowTitle = 'bds: $svc (:$port)'"
        "cd '$repo\backend'"
        "New-Item -ItemType Directory -Force -Path '$repo\logs' | Out-Null"
        "Get-Content '$repo\.env' | ForEach-Object { if (`$_ -match '^\s*([^#][^=]*)=(.*)`$') { [System.Environment]::SetEnvironmentVariable(`$matches[1].Trim(), `$matches[2].Trim()) } }"
        "`$env:HTTP_ADDR = ':$port'"
        "go run ./services/$svc/cmd/server *>&1 | Tee-Object -FilePath '$logFile' -Append"
    )
    return ($lines -join "; ")
}

# --- 2. Backend services ---
Write-Host ""
Write-Host "[2/4] Launching backend services in separate windows..." -ForegroundColor Yellow
foreach ($s in $services) {
    $cmdString = Build-ServiceCommand -repo $repo -svc $s.Name -port $s.Port
    Start-Process powershell -ArgumentList "-NoExit", "-Command", $cmdString
    Start-Sleep -Milliseconds 300
}

Write-Host "Launching gateway (:8080) last..."
$gatewayCmd = Build-ServiceCommand -repo $repo -svc $gateway.Name -port $gateway.Port
Start-Process powershell -ArgumentList "-NoExit", "-Command", $gatewayCmd

# --- 3. Frontend ---
Write-Host ""
Write-Host "[3/4] Launching frontend..." -ForegroundColor Yellow
$frontendLines = @(
    "`$host.ui.RawUI.WindowTitle = 'bds: frontend (:3000)'"
    "cd '$repo\frontend'"
    "New-Item -ItemType Directory -Force -Path '$repo\logs' | Out-Null"
    "npm run dev *>&1 | Tee-Object -FilePath '$repo\logs\frontend.log' -Append"
)
Start-Process powershell -ArgumentList "-NoExit", "-Command", ($frontendLines -join "; ")

Write-Host ""
Write-Host "All windows launched. Waiting 25s before checking health..." -ForegroundColor Cyan
Start-Sleep -Seconds 25

# --- 4. Health check - plain array again, no dictionary lookups at all ---
Write-Host ""
Write-Host "=== Health check ===" -ForegroundColor Cyan
$allServices = @($gateway) + $services
$failed = @()
foreach ($s in ($allServices | Sort-Object Port)) {
    try {
        $r = Invoke-WebRequest -Uri "http://localhost:$($s.Port)/healthz" -UseBasicParsing -TimeoutSec 5
        Write-Host ("{0,-15} :{1,-5} {2}" -f $s.Name, $s.Port, $r.StatusCode) -ForegroundColor Green
    } catch {
        Write-Host ("{0,-15} :{1,-5} DOWN" -f $s.Name, $s.Port) -ForegroundColor Red
        $failed += $s.Name
    }
}

Write-Host ""
if ($failed.Count -gt 0) {
    Write-Host ("NOT healthy yet: " + ($failed -join ", ")) -ForegroundColor Red
    Write-Host "Check each service's own window for compile errors, or re-run check-platform.ps1 in a minute."
} else {
    Write-Host "All 13 services healthy." -ForegroundColor Green
}

Write-Host ""
Write-Host "Frontend: http://localhost:3000"
