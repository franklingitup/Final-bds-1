# check-platform.ps1
# Quick status check of every service, docker infra, and the kind cluster -
# without starting or restarting anything. Safe to run anytime.
#
# For every port in $ports (the 13 backend services, plus the frontend on
# :3000), this checks two independent things and FAILS (non-zero exit) if
# either is wrong:
#   1. Exactly one process is LISTENing on the port (zero = service is down;
#      more than one = a stray/duplicate process is present - the exact
#      problem that silently broke logs\gateway.log earlier: a manually
#      started debug binary quietly served traffic on :8080 instead of the
#      `go run` process start-platform.ps1 launched, and health checks alone
#      never caught it because *something* was still answering).
#   2. The service actually answers (healthz for backend services, a plain
#      GET for the frontend).

# Plain array of objects - deliberately NOT a hashtable/[ordered]@{}, since
# PowerShell's OrderedDictionary indexer has repeatedly caused subtle bugs
# with integer keys (ambiguous positional-vs-key lookup: $services[8080]
# silently resolves as "element at index 8080", not "value for key 8080",
# and returns $null with no error). Arrays of objects have no such ambiguity.
# See the identical note in start-platform.ps1.
$services = @(
    [PSCustomObject]@{ Port = 8080; Name = "gateway" }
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
$frontendPort = 3000

$failed = @()

function Test-PortOwnership {
    param([int]$Port, [string]$Name)

    $conns = Get-NetTCPConnection -LocalPort $Port -State Listen -ErrorAction SilentlyContinue
    $pids = @($conns | Select-Object -ExpandProperty OwningProcess -Unique)

    if ($pids.Count -eq 0) {
        Write-Host ("{0,-15} :{1,-5} NO PROCESS listening" -f $Name, $Port) -ForegroundColor Red
        return $false
    }
    if ($pids.Count -gt 1) {
        $procDesc = ($pids | ForEach-Object {
            $p = Get-Process -Id $_ -ErrorAction SilentlyContinue
            if ($p) { "$($p.ProcessName)(pid=$_)" } else { "pid=$_" }
        }) -join ", "
        Write-Host ("{0,-15} :{1,-5} MULTIPLE PROCESSES listening: {2}" -f $Name, $Port, $procDesc) -ForegroundColor Red
        return $false
    }

    $proc = Get-Process -Id $pids[0] -ErrorAction SilentlyContinue
    $procDesc = if ($proc) { "$($proc.ProcessName)(pid=$($pids[0]))" } else { "pid=$($pids[0])" }
    Write-Host ("{0,-15} :{1,-5} one process: {2}" -f $Name, $Port, $procDesc) -ForegroundColor Green
    return $true
}

Write-Host "=== Port ownership (exactly one process per port) ===" -ForegroundColor Cyan
foreach ($s in ($services | Sort-Object Port)) {
    if (-not (Test-PortOwnership -Port $s.Port -Name $s.Name)) {
        $failed += "$($s.Name) (:$($s.Port)) - port ownership"
    }
}
if (-not (Test-PortOwnership -Port $frontendPort -Name "frontend")) {
    $failed += "frontend (:$frontendPort) - port ownership"
}

Write-Host "`n=== Backend services: healthz ===" -ForegroundColor Cyan
foreach ($s in ($services | Sort-Object Port)) {
    $name = $s.Name
    $port = $s.Port
    try {
        $r = Invoke-WebRequest -Uri "http://localhost:$port/healthz" -UseBasicParsing -TimeoutSec 3
        Write-Host ("{0,-15} :{1,-5} {2}" -f $name, $port, $r.StatusCode) -ForegroundColor Green
        if ($r.StatusCode -ne 200) { $failed += "$name (:$port) - healthz returned $($r.StatusCode)" }
    } catch {
        Write-Host ("{0,-15} :{1,-5} DOWN" -f $name, $port) -ForegroundColor Red
        $failed += "$name (:$port) - healthz unreachable"
    }
}

Write-Host "`n=== Frontend ===" -ForegroundColor Cyan
try {
    $r = Invoke-WebRequest -Uri "http://localhost:$frontendPort/" -UseBasicParsing -TimeoutSec 5
    Write-Host ("{0,-15} :{1,-5} {2}" -f "frontend", $frontendPort, $r.StatusCode) -ForegroundColor Green
    if ($r.StatusCode -ne 200) { $failed += "frontend (:$frontendPort) - returned $($r.StatusCode)" }
} catch {
    Write-Host ("{0,-15} :{1,-5} DOWN" -f "frontend", $frontendPort) -ForegroundColor Red
    $failed += "frontend (:$frontendPort) - unreachable"
}

Write-Host "`n=== Docker infra ===" -ForegroundColor Cyan
docker ps --filter "name=bdsplatform" --format "table {{.Names}}\t{{.Status}}"

Write-Host "`n=== kind cluster (kind-bds) ===" -ForegroundColor Cyan
try {
    kubectl --context kind-bds -n platform-agent get pods 2>$null
} catch {
    Write-Host "kind cluster unreachable" -ForegroundColor Red
}

Write-Host "`n=== Current lease holder ===" -ForegroundColor Cyan
kubectl --context kind-bds -n platform-agent get lease platform-agent-leader -o jsonpath='{.spec.holderIdentity}' 2>$null
Write-Host ""

Write-Host ""
if ($failed.Count -gt 0) {
    Write-Host "=== FAILED ($($failed.Count)) ===" -ForegroundColor Red
    foreach ($f in $failed) { Write-Host "  - $f" -ForegroundColor Red }
    exit 1
} else {
    Write-Host "=== All checks passed: 14/14 ports each have exactly one healthy process ===" -ForegroundColor Green
    exit 0
}
