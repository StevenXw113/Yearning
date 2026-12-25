param([switch]$InitializeLocalAdmin)
# Run after frontend build and tests. Only updates an existing, managed local host.
$ErrorActionPreference = 'Stop'
$root = (Get-Item -LiteralPath $PSScriptRoot).Parent.FullName
$dir = Join-Path $root '.runtime\local-dev'
$exe = Join-Path $dir 'yearning.exe'
$mysql = Join-Path $dir 'mysql-8.4.13.1-winx64\bin'
$conf = Join-Path $dir 'conf.toml'
$cfg = Get-Content -LiteralPath $conf -Raw -Encoding UTF8
if ($cfg -notmatch '(?m)^Host = "127\.0\.0\.1"\s*$' -or $cfg -notmatch '(?m)^Port = "13306"\s*$' -or
    $cfg -notmatch '(?m)^Db = "yearning_dev"\s*$' -or $cfg -notmatch '(?m)^RpcAddr = "127\.0\.0\.1:13307"\s*(#.*)?$') {
    throw 'Expected loopback development configuration'
}
# Verify a usable authentication path before touching the managed API host.
$usingSSO = $cfg -match '(?ms)^\[SSO\]\s*\r?\n(?:(?!^\[).)*?^Enable\s*=\s*true\b'
if ($env:SSO_ENABLE) { $usingSSO = $env:SSO_ENABLE -in @('1','true','t') }
if ($usingSSO -and [string]::IsNullOrWhiteSpace($env:SSO_CLIENT_SECRET)) {
    throw 'SSO is enabled but SSO_CLIENT_SECRET is not supplied to the managed host.'
}
$usingOIDC = $cfg -match '(?ms)^\[OIDC\]\s*\r?\n(?:(?!^\[).)*?^Enable\s*=\s*true\b'
if ($env:OIDC_ENABLE) {
    if ($env:OIDC_ENABLE -notin @('1','true','t','0','false','f')) { throw 'Invalid OIDC_ENABLE.' }
    $usingOIDC = $env:OIDC_ENABLE -in @('1','true','t')
}
if ($usingOIDC -and $usingSSO) { throw 'Enable only one enterprise login protocol.' }
if ($usingOIDC -and [string]::IsNullOrWhiteSpace($env:OIDC_CLIENT_SECRET)) {
    throw 'OIDC_CLIENT_SECRET is required when OIDC is enabled.'
}
$usingLocal = $cfg -match '(?ms)^\[LocalAdmin\]\s*\r?\n(?:(?!^\[).)*?^Enable\s*=\s*true\b'
if (!$usingSSO -and !$usingOIDC -and !$usingLocal) { throw 'No login provider configured.' }
if ($InitializeLocalAdmin -and !$usingLocal) { throw 'Enable LocalAdmin before initialization.' }
function Read-InitialPassword {
    $file = Join-Path $env:LOCALAPPDATA 'Yearning\yearning-dev-local-admin.dpapi'
    return ConvertTo-SecureString ([IO.File]::ReadAllText($file))
}
function Get-ManagedHost {
    $proc = Get-Process -Id ([int](Get-Content -LiteralPath "$dir\hostapp.pid"))
    if ($proc.Path -ne $exe) { throw 'Host ownership mismatch' }
    return $proc
}
function Start-LocalHost {
    param([switch]$Bootstrap)
    $saved = @{}
    try {
        foreach ($v in (Get-ChildItem Env: | Where-Object Name -match '^(MYSQL_|RPC_|ENGINE_|YEARNING_|SECRET_KEY$|Y_LANG$)')) {
            $saved[$v.Name]=$v.Value
            Remove-Item -LiteralPath "Env:$($v.Name)"
        }
        if ($Bootstrap) {
            $initial = Read-InitialPassword
            try { $env:YEARNING_LOCAL_ADMIN_INITIAL_PASSWORD = [Net.NetworkCredential]::new('', $initial).Password }
            finally { $initial.Dispose() }
        }
        $p = Start-Process -WindowStyle Hidden -FilePath $exe -ArgumentList @('run','-c',"`"$conf`"",'-p','8000') -WorkingDirectory $dir -RedirectStandardOutput "$dir\hostapp.out.log" -RedirectStandardError "$dir\hostapp.err.log" -PassThru
        $p.Id | Set-Content -LiteralPath "$dir\hostapp.pid"
    } finally {
        if ($Bootstrap) { $env:YEARNING_LOCAL_ADMIN_INITIAL_PASSWORD = $null }
        foreach ($key in $saved.Keys) { Set-Item -Path "Env:$key" -Value $saved[$key] }
    }
    for ($i=0; $i -lt 60; $i++) {
        if ($p.HasExited) { break }
        try {
            if ((Invoke-WebRequest -UseBasicParsing -Uri 'http://127.0.0.1:8000/readyz' -TimeoutSec 2).StatusCode -eq 200) {
                Write-Output "Local host ready (PID $($p.Id))"
                return
            }
        } catch { }
        Start-Sleep -Milliseconds 500
    }
    throw 'Host not ready; inspect local hostapp logs'
}
$original = Get-ManagedHost
$dist = Join-Path $root 'src\service\dist'
$release = Join-Path $root 'front\dist'
foreach ($path in @('.runtime','.runtime\local-dev','src','src\service','front','front\dist','src\service\dist')) {
    if ((Get-Item -LiteralPath (Join-Path $root $path)).Attributes -band [IO.FileAttributes]::ReparsePoint) {throw "Refusing linked path: $path"}
}
if (!(Test-Path -LiteralPath "$release\index.html") -or (Resolve-Path -LiteralPath $dist).Path -ne "$root\src\service\dist") {throw 'Check the frontend build paths'}
$backup = Join-Path $dir ('backup-' + (Get-Date -Format 'yyyyMMdd-HHmmss-fff'))
New-Item -ItemType Directory -Path $backup | Out-Null
if ((Resolve-Path -LiteralPath $backup).Path -ne $backup) { throw 'Unexpected backup location' }
Move-Item -LiteralPath $dist -Destination "$backup\dist"
Copy-Item -LiteralPath $release -Destination $dist -Recurse
python "$dir\overlay.py"
if ($LASTEXITCODE) {throw 'Loopback overlay failed'}
$next = Join-Path $dir 'yearning.next.exe'
go build -C $root "-overlay=$dir\overlay.json" -o $next .
if ($LASTEXITCODE) {throw 'Build failed; running service unchanged'}
$dbArgs = @("--defaults-file=$dir\db-admin.ini",'--protocol=TCP','--host=127.0.0.1','--port=13306')
if ($usingLocal) {
    $count = & "$mysql\mysql.exe" @dbArgs -N -B yearning_dev -e "SELECT COUNT(*) FROM core_members WHERE username='local_admin' OR subject='local:local_admin'"
    if ($LASTEXITCODE -or ($InitializeLocalAdmin -and $count -ne '0') -or (!$InitializeLocalAdmin -and $count -ne '1')) {
        throw 'Check local_admin identity. Use -InitializeLocalAdmin only for the first installation.'
    }
    if ($InitializeLocalAdmin) { (Read-InitialPassword).Dispose() }
}
$active = & "$mysql\mysql.exe" @dbArgs -N -B yearning_dev -e "SELECT COUNT(*) FROM core_sql_orders WHERE status=3 OR queue_state IN ('queued','sequenced','claimed','running','cancelling')"
if ($LASTEXITCODE -or $active -ne '0') { throw 'Cannot confirm idle local execution queue' }
& "$mysql\mysqldump.exe" @dbArgs --single-transaction --no-tablespaces --set-gtid-purged=OFF "--result-file=$backup\yearning_dev.sql" yearning_dev
if ($LASTEXITCODE -or !(Get-Item -LiteralPath "$backup\yearning_dev.sql").Length) {throw 'Metadata backup failed'}
Copy-Item -LiteralPath $exe -Destination "$backup\yearning.exe"
Write-Output "Local backup: $backup"
$proc = Get-ManagedHost
if ($proc.Id -ne $original.Id) {throw 'Host changed during build'}
Stop-Process -InputObject $proc -ErrorAction Stop
if (!$proc.WaitForExit(15000)) {throw 'Host did not stop'}
try {
    Copy-Item -LiteralPath $next -Destination $exe -Force
    Start-LocalHost -Bootstrap:$InitializeLocalAdmin
} catch {
    if (Get-Process -Id ([int](Get-Content -LiteralPath "$dir\hostapp.pid")) -ErrorAction SilentlyContinue) {
        $failed = Get-ManagedHost
        Stop-Process -InputObject $failed
        if (!$failed.WaitForExit(15000)) {throw 'Failed host did not stop'}
    }
    Copy-Item -LiteralPath "$backup\yearning.exe" -Destination $exe -Force
    Start-LocalHost
    throw 'Local deployment failed; restored previous executable'
}
