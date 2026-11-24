[CmdletBinding()]
param(
    [string]$ClusterName = "bds",
    [string]$RegistryName = "kind-registry",
    [int]$HostPort = 5001
)

$ErrorActionPreference = "Stop"

function Assert-LastExitCode([string]$Action) {
    if ($LASTEXITCODE -ne 0) {
        throw "$Action failed with exit code $LASTEXITCODE"
    }
}

foreach ($command in @("docker", "kind", "kubectl")) {
    if (-not (Get-Command $command -ErrorAction SilentlyContinue)) {
        throw "Required command '$command' was not found on PATH."
    }
}

$clusters = @(& kind get clusters)
Assert-LastExitCode "List kind clusters"
if ($clusters -notcontains $ClusterName) {
    throw "Kind cluster '$ClusterName' does not exist. Create it before configuring the registry."
}

$containers = @(& docker ps -a --format '{{.Names}}')
Assert-LastExitCode "List Docker containers"
$registryExists = $containers -contains $RegistryName
if (-not $registryExists) {
    & docker run -d --restart=always -p "127.0.0.1:${HostPort}:5000" --name $RegistryName registry:2
    Assert-LastExitCode "Create local registry"
} else {
    $registryInfo = @(& docker inspect $RegistryName) | ConvertFrom-Json
    Assert-LastExitCode "Inspect local registry port"
    $configuredPort = $registryInfo[0].NetworkSettings.Ports.'5000/tcp'[0].HostPort
    if ($configuredPort -ne "$HostPort") {
        throw "Container '$RegistryName' already publishes port $configuredPort, expected $HostPort."
    }
    if (-not $registryInfo[0].State.Running) {
        & docker start $RegistryName
        Assert-LastExitCode "Start local registry"
    }
}

$networksJson = & docker inspect -f '{{json .NetworkSettings.Networks}}' $RegistryName
Assert-LastExitCode "Inspect local registry networks"
$networks = $networksJson | ConvertFrom-Json
if (-not $networks.PSObject.Properties["kind"]) {
    & docker network connect kind $RegistryName
    Assert-LastExitCode "Connect local registry to kind network"
}

$nodes = @(& kind get nodes --name $ClusterName)
Assert-LastExitCode "List kind nodes"
foreach ($node in $nodes) {
    $containerdConfig = & docker exec $node cat /etc/containerd/config.toml
    Assert-LastExitCode "Inspect containerd registry configuration on $node"
    $configPath = $containerdConfig |
        Select-String -Pattern 'config_path = "/etc/containerd/certs.d"' -SimpleMatch
    if (-not $configPath) {
        @'

[plugins."io.containerd.grpc.v1.cri".registry]
  config_path = "/etc/containerd/certs.d"
'@ | & docker exec -i $node sh -c 'cat >> /etc/containerd/config.toml'
        Assert-LastExitCode "Enable containerd registry hosts on $node"
        & docker exec $node systemctl restart containerd
        Assert-LastExitCode "Restart containerd on $node"
    }

    foreach ($registryHost in @("${RegistryName}:5000", "localhost:${HostPort}")) {
        $hostsToml = @"
server = "http://${RegistryName}:5000"

[host."http://${RegistryName}:5000"]
  capabilities = ["pull", "resolve", "push"]
  skip_verify = true
"@
        & docker exec $node mkdir -p "/etc/containerd/certs.d/$registryHost"
        Assert-LastExitCode "Create registry host directory on $node"
        $hostsToml | & docker exec -i $node sh -c "cat > '/etc/containerd/certs.d/$registryHost/hosts.toml'"
        Assert-LastExitCode "Write registry hosts configuration on $node"
    }
}

$localRegistryConfig = @"
apiVersion: v1
kind: ConfigMap
metadata:
  name: local-registry-hosting
  namespace: kube-public
data:
  localRegistryHosting.v1: |
    host: "localhost:${HostPort}"
    help: "https://kind.sigs.k8s.io/docs/user/local-registry/"
"@
$localRegistryConfig | & kubectl apply -f -
Assert-LastExitCode "Publish local registry discovery ConfigMap"

Write-Host "Local kind registry is ready."
Write-Host "Host push address: localhost:${HostPort}"
Write-Host "Kaniko/pod address: ${RegistryName}:5000"
