# These SHA-256 values cover the full archives, including the dependencies of sign.
# Verify NuGet signatures and compare NSIS tools with the upstream ZIP on updates.
$ErrorActionPreference = 'Stop'
$root = Join-Path $env:RUNNER_TEMP ("release-tools-" + [guid]::NewGuid())
New-Item -ItemType Directory -Path $root | Out-Null
function Get-ReleaseTool($Name, $Version, $Digest) {
    $url = "https://api.nuget.org/v3-flatcontainer/$Name/$Version/$Name.$Version.nupkg"
    $archive = Join-Path $root "$Name.zip"
    Invoke-WebRequest -Uri $url -OutFile $archive
    if ((Get-FileHash -LiteralPath $archive -Algorithm SHA256).Hash -ne $Digest) {
        throw "Rejected $Name $Version. The archive does not match the reviewed SHA-256."
    }
    $dir = Join-Path $root $Name
    [System.IO.Compression.ZipFile]::ExtractToDirectory($archive, $dir)
    return (Join-Path $dir 'tools')
}
$python = Get-ReleaseTool 'python' '3.13.11' '56060654F7A552992CF27F64AC427001446F2C3F15B6ACB41B1B8F38A75B5403'
$nsis = Get-ReleaseTool 'nsis-tool' '3.13.0' '11B9880836E6D25389A63D2D3F547FD8638C094E5BED4B7AE436E252F8511E3C'
$sign = Get-ReleaseTool 'sign' '0.9.1-beta.25278.1' '698584698221726469442C76E78B09B20123EE3ABA054D80D3E12AA5F3CF674B'
@("NTK_PYTHON=$python\python.exe", "NSISDIR=$nsis", "NTK_MAKENSIS=$nsis\Bin\makensis.exe",
  "NTK_SIGN=$sign\net8.0\any\sign.dll") | Out-File -FilePath $env:GITHUB_ENV -Append -Encoding utf8
