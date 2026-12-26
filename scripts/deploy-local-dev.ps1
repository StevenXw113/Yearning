param([switch]$InitializeLocalAdmin, [switch]$IncludeEngine)
# Run after frontend build and tests. Replace only managed loopback processes. Include the engine for protocol changes.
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
function Assert-Listener([int]$Port, [int]$Owner) {
    $tcp = @(Get-NetTCPConnection -State Listen -LocalPort $Port)
    if ($tcp.Count -ne 1 -or $tcp[0].LocalAddress -ne '127.0.0.1' -or $tcp[0].OwningProcess -ne $Owner) {
        throw "Port $Port is not owned exclusively by the managed loopback service"
    }
}
function Assert-MetadataOwner {
    $parent = [int](Get-Content -LiteralPath "$dir\mysql.pid")
    if ((Get-Process -Id $parent).Path -ne "$mysql\mysqld.exe") { throw 'Unknown local MySQL owner' }
    $owner = Get-CimInstance Win32_Process -Filter ('ProcessId=' + (Get-NetTCPConnection -State Listen -LocalPort 13306).OwningProcess)
    if ($owner.ExecutablePath -ne "$mysql\mysqld.exe" -or ($owner.ProcessId -ne $parent -and $owner.ParentProcessId -ne $parent)) {
        throw 'Metadata listener is not the managed MySQL instance'
    }
    Assert-Listener 13306 $owner.ProcessId
}
function Get-ManagedProcess([string]$Name, [string]$Path, [string]$ArgsPattern, [int]$Port) {
    $proc = Get-Process -Id ([int](Get-Content -LiteralPath "$dir\$Name.pid"))
    $info = Get-CimInstance Win32_Process -Filter "ProcessId=$($proc.Id)"
    if ($proc.Path -ne $Path -or $info.CommandLine -notmatch ('^"?' + [regex]::Escape($Path) + '"? ' + $ArgsPattern + '\s*$')) {
        throw "$Name ownership mismatch"
    }
    Assert-Listener $Port $proc.Id
    return $proc
}
function Get-ManagedHost {
    Get-ManagedProcess hostapp $exe ('run -c "?' + [regex]::Escape($conf) + '"? -p 8000') 8000
}
function Get-ManagedEngine {
    Get-ManagedProcess engine $engineExe '-addr 127\.0\.0\.1:13307' 13307
}
function Start-LocalEngine {
    $p = Start-Process -WindowStyle Hidden -FilePath $engineExe -WorkingDirectory $dir -ArgumentList @('-addr','127.0.0.1:13307') -Environment @{ENGINE_AUTH_TOKEN=$engineToken} -RedirectStandardOutput "$dir\engine.out.log" -RedirectStandardError "$dir\engine.err.log" -PassThru
    $script:startedEngine = $p
    $p.Id | Set-Content -LiteralPath "$dir\engine.pid"
    for ($i=0; $i -lt 60 -and !$p.HasExited; $i++) {
        try {
            $ready = (Invoke-WebRequest -Uri 'http://127.0.0.1:13307/healthz' -TimeoutSec 2).StatusCode -eq 200
        } catch { $ready = $false }
        if ($ready) {
            Assert-Listener 13307 $p.Id
            Write-Output "Local engine ready (PID $($p.Id))"
            return
        }
        Start-Sleep -Milliseconds 500
    }
    throw 'Engine not ready; inspect local engine logs'
}
function Stop-ManagedProcess($Process) {
    if (!$Process -or $Process.HasExited) { return }
    Stop-Process -InputObject $Process -ErrorAction Stop
    if (!$Process.WaitForExit(15000)) { throw 'Managed process did not stop' }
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
        $script:startedHost = $p
        $p.Id | Set-Content -LiteralPath "$dir\hostapp.pid"
    } finally {
        if ($Bootstrap) { $env:YEARNING_LOCAL_ADMIN_INITIAL_PASSWORD = $null }
        foreach ($key in $saved.Keys) { Set-Item -Path "Env:$key" -Value $saved[$key] }
    }
    for ($i=0; $i -lt 60; $i++) {
        if ($p.HasExited) { break }
        try {
            if ((Invoke-WebRequest -UseBasicParsing -Uri 'http://127.0.0.1:8000/readyz' -TimeoutSec 2).StatusCode -eq 200) {
                Assert-Listener 8000 $p.Id
                Write-Output "Local host ready (PID $($p.Id))"
                return
            }
        } catch { }
        Start-Sleep -Milliseconds 500
    }
    throw 'Host not ready; inspect local hostapp logs'
}
$engineExe = Join-Path $dir 'engine.exe'
$engineNext = Join-Path $dir 'engine.next.exe'
$startedHost = $startedEngine = $null
foreach ($name in @('engine.exe','engine.next.exe','yearning.exe','yearning.next.exe','hostapp.pid','engine.pid','mysql.pid','conf.toml','db-admin.ini','engine.out.log','engine.err.log','hostapp.out.log','hostapp.err.log')) {
    $item = Get-Item -LiteralPath (Join-Path $dir $name) -ErrorAction SilentlyContinue
    if ($item -and ($item.Attributes -band [IO.FileAttributes]::ReparsePoint)) { throw "Refusing linked file: $name" }
}
Assert-MetadataOwner
$original = Get-ManagedHost
$originalEngine = Get-ManagedEngine
if ($IncludeEngine) {
    if (!(Get-Command Start-Process).Parameters.ContainsKey('Environment') -or (Get-ChildItem Env:ENGINE_*)) {
        throw 'Engine deployment requires clean PowerShell 7.4+ environment'
    }
    if ($cfg -notmatch '(?m)^RpcToken = "([0-9a-f]{64})"\s*(#.*)?$') {throw 'Managed engine token not configured'}
    $engineToken = $Matches[1]
}
$dist = Join-Path $root 'src\service\dist'
$release = Join-Path $root 'front\dist'
foreach ($path in @('.runtime','.runtime\local-dev','src','src\service','front','front\dist','src\service\dist')) {
    if ((Get-Item -LiteralPath (Join-Path $root $path)).Attributes -band [IO.FileAttributes]::ReparsePoint) {throw "Refusing linked path: $path"}
}
if (!(Test-Path -LiteralPath "$release\index.html") -or (Resolve-Path -LiteralPath $dist).Path -ne "$root\src\service\dist") {throw 'Check the frontend build paths'}
$backup = Join-Path $dir ('backup-' + (Get-Date -Format 'yyyyMMdd-HHmmss-fff'))
New-Item -ItemType Directory -Path $backup | Out-Null
if ((Resolve-Path -LiteralPath $backup).Path -ne $backup) { throw 'Unexpected backup location' }
if ($IncludeEngine) {
    go build -C "$root\engine" -o $engineNext ./cmd/engine
    if ($LASTEXITCODE) {throw 'Engine build failed; running services unchanged'}
    Copy-Item -LiteralPath $engineExe -Destination "$backup\engine.exe"
}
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
function Assert-Idle {
    $active = & "$mysql\mysql.exe" @dbArgs -N -B yearning_dev -e "SELECT COUNT(*) FROM core_sql_orders WHERE status=3 OR queue_state IN ('queued','sequenced','claimed','running','cancelling')"
    if ($LASTEXITCODE -or $active -ne '0') { throw 'Cannot confirm idle local execution queue' }
}
Assert-Idle
& "$mysql\mysqldump.exe" @dbArgs --single-transaction --no-tablespaces --set-gtid-purged=OFF "--result-file=$backup\yearning_dev.sql" yearning_dev
if ($LASTEXITCODE -or !(Get-Item -LiteralPath "$backup\yearning_dev.sql").Length) {throw 'Metadata backup failed'}
Copy-Item -LiteralPath $exe -Destination "$backup\yearning.exe"
if ((Get-Content -LiteralPath $conf -Raw -Encoding UTF8) -cne $cfg) {throw 'Configuration changed during build'}
Assert-MetadataOwner
$proc = Get-ManagedHost
$engineProc = Get-ManagedEngine
if ($proc.Id -ne $original.Id -or $engineProc.Id -ne $originalEngine.Id -or $original.HasExited -or $originalEngine.HasExited) {throw 'Service ownership changed during build'}
Assert-Idle
Stop-ManagedProcess $proc
try {
    Assert-Idle
    if ($IncludeEngine) {
        Stop-ManagedProcess $engineProc
        Copy-Item -LiteralPath $engineNext -Destination $engineExe -Force
        if ((Get-FileHash $engineNext).Hash -ne (Get-FileHash $engineExe).Hash) {throw 'Engine binary mismatch'}
        Start-LocalEngine
    }
    Copy-Item -LiteralPath $next -Destination $exe -Force
    Start-LocalHost -Bootstrap:$InitializeLocalAdmin
} catch {
    # Only stop processes launched in this invocation, never a new port owner.
    Stop-ManagedProcess $startedHost
    if ($IncludeEngine -and $engineProc.HasExited) {
        Stop-ManagedProcess $startedEngine
        Copy-Item -LiteralPath "$backup\engine.exe" -Destination $engineExe -Force
        Start-LocalEngine
    }
    Copy-Item -LiteralPath "$backup\yearning.exe" -Destination $exe -Force
    Start-LocalHost
    throw 'Local deployment failed; restored previous executables'
}
