# Only handles the initial password for the Windows development instance.
[CmdletBinding()]
param(
    [Parameter(Mandatory,ParameterSetName='Copy')][switch]$Copy,
    [Parameter(Mandatory,ParameterSetName='Initialize')][switch]$Initialize
)
$ErrorActionPreference='Stop'
if ($env:OS -ne 'Windows_NT') { throw 'Windows user-scoped DPAPI is required.' }
$store = Join-Path $env:LOCALAPPDATA 'Yearning'
$file = Join-Path $store 'yearning-dev-local-admin.dpapi'
if ($Initialize) {
    [IO.Directory]::CreateDirectory($store) | Out-Null
    if ((Get-Item -LiteralPath $store).Attributes -band [IO.FileAttributes]::ReparsePoint) { throw 'Refusing linked credential store.' }
    if (Test-Path -LiteralPath $file) { throw 'Initial credential already exists.' }
    $bytes = New-Object byte[] 32
    $rng = [Security.Cryptography.RandomNumberGenerator]::Create()
    try { $rng.GetBytes($bytes) } finally { $rng.Dispose() }
    $secret = ConvertTo-SecureString ([Convert]::ToBase64String($bytes)) -AsPlainText -Force
    try {
        [IO.File]::WriteAllText($file, (ConvertFrom-SecureString $secret))
    } finally { $secret.Dispose() }
    Write-Output 'Stored the initial password protected by Windows DPAPI.'
} elseif ($Copy) {
    $secure = ConvertTo-SecureString ([IO.File]::ReadAllText($file))
    try {
        Set-Clipboard -Value ([Net.NetworkCredential]::new('', $secure).Password)
        Write-Output 'Initial local_admin password copied. Clear the clipboard after use.'
    } finally { $secure.Dispose() }
}
