param([Parameter(Mandatory)][string[]]$Files)
$ErrorActionPreference = 'Stop'
# Azure Artifact Signing rotates the leaf. Check the durable profile EKU
# shared by independently validated releases 1.21.179 and SIMM 3.6.42.
$profile = '1.3.6.1.4.1.311.97.830107151.675134192.587422183.839883491'
foreach ($file in $Files) {
    $sig = Get-AuthenticodeSignature -LiteralPath $file
    $eku = $sig.SignerCertificate.Extensions | Where-Object { $_.Oid.Value -eq '2.5.29.37' }
    if ($sig.Status -ne 'Valid' -or $sig.SignatureType -ne 'Authenticode' -or
        !$sig.TimeStamperCertificate -or $profile -notin $eku.EnhancedKeyUsages.Value) {
        throw "Expected a valid, timestamped Network Toolkit signature on $file."
    }
}
