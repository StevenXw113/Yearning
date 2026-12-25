# Run in a dedicated terminal. Only the managed development instance is supported.
param([switch]$ValidateOnly)
$ErrorActionPreference = 'Stop'
$root = (Get-Item -LiteralPath $PSScriptRoot).Parent.FullName
$runtime = Join-Path $root '.runtime\local-dev'
$dir = Join-Path $runtime 'https'
$dist = Join-Path $root 'front\dist'
$exe = Join-Path $dir 'yearning-web.exe'
$config = Join-Path $dir 'web.toml'
if ($env:WEB_PUBLIC_URL) { throw 'Unset WEB_PUBLIC_URL for loopback deployment.' }
Push-Location -LiteralPath $root
try { & "$runtime\verify-managed.ps1" } finally { Pop-Location }
foreach ($file in @("$root\.runtime",$runtime,$dir,"$dir\server.pem","$dir\server-key.pem","$root\front",$dist,"$dist\index.html")) {
    if ((Get-Item -LiteralPath $file).Attributes -band [IO.FileAttributes]::ReparsePoint) { throw 'Linked runtime path' }
}
foreach ($file in @($exe,$config)) {
    if ((Test-Path -LiteralPath $file) -and ((Get-Item -LiteralPath $file).Attributes -band [IO.FileAttributes]::ReparsePoint)) { throw 'Linked output path' }
}
$localConfig = @"
[Server]
Listen = '127.0.0.1:8443'
PublicURL = 'https://127.0.0.1:8443'
StaticDir = '$dist'
[HTTPS]
CertFile = '$dir\server.pem'
KeyFile = '$dir\server-key.pem'
[Backend]
URL = 'http://127.0.0.1:8000'
"@
if (Test-Path -LiteralPath $config) {
    if ((Get-Content -LiteralPath $config -Raw).Trim() -ne $localConfig.Trim()) { throw 'Unexpected local web configuration' }
} else { [IO.File]::WriteAllText($config, $localConfig) }
if (!$ValidateOnly -and (netstat -ano -p tcp | Where-Object { $_ -match ':8443\s+\S+\s+LISTENING\s+\d+\s*$' })) { throw 'HTTPS port is occupied; no process was stopped.' }
go build -C "$root\web" -o $exe ./cmd/web
if ($LASTEXITCODE) { throw 'Echo build failed' }
& $exe -config $config -validate
if ($LASTEXITCODE) { throw 'Web preflight failed' }
if (!$ValidateOnly) { & $exe -config $config }
