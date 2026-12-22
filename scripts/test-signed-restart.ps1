# Exercise signed, released Windows binaries on a fresh hosted VM. The first
# case crosses the helper protocol change. The second repairs the previous
# Editor and Terminal. Failure cases use the new helper and distinct signed
# bytes so restored files are distinguishable from their failed replacements.
[CmdletBinding()]
param()
$ErrorActionPreference = 'Stop'
$ProgressPreference = 'SilentlyContinue'
if ($env:GITHUB_ACTIONS -ne 'true' -or $env:RUNNER_ENVIRONMENT -ne 'github-hosted' -or
    $env:RUNNER_OS -ne 'Windows' -or $env:GITHUB_EVENT_NAME -ne 'workflow_dispatch' -or
    $env:GITHUB_REPOSITORY -ne 'TechSavageWorks/network-toolkit') {
    throw 'This check requires a disposable Windows runner on a manual repository run.'
}

function Get-FileDigest([string]$File) {
    (Get-FileHash -LiteralPath $File -Algorithm SHA256).Hash.ToLowerInvariant()
}

function Get-TextDigest([string]$Text) {
    [Convert]::ToHexString([Security.Cryptography.SHA256]::HashData([Text.Encoding]::UTF8.GetBytes($Text))).ToLowerInvariant()
}

function New-PrivateFolder([string]$Path) {
    $acl = [Security.AccessControl.DirectorySecurity]::new()
    $sid = [Security.Principal.WindowsIdentity]::GetCurrent().User
    $acl.SetAccessRuleProtection($true, $false)
    $acl.AddAccessRule([Security.AccessControl.FileSystemAccessRule]::new(
        $sid, 'FullControl', 'ContainerInherit, ObjectInherit', 'None', 'Allow'))
    if (Test-Path -LiteralPath $Path) { throw 'Expected an unused test folder.' }
    [IO.FileSystemAclExtensions]::Create([IO.DirectoryInfo]::new($Path), $acl)
}

function Wait-ForEvidence([string]$Message, [scriptblock]$Condition, [int]$Seconds = 25) {
    $deadline = [DateTime]::UtcNow.AddSeconds($Seconds)
    do {
        try {
            if (& $Condition) { return }
        } catch [IO.IOException] {
            # The publisher may still hold its output file.
        }
        Start-Sleep -Milliseconds 160
    } while ([DateTime]::UtcNow -lt $deadline)
    throw "Timed out waiting for $Message"
}

$base = Join-Path $env:RUNNER_TEMP ('ntk test ' + [guid]::NewGuid().ToString('N').Substring(0,16))
New-PrivateFolder $base
$old = '1.21.179'
$new = '1.21.180'
$archives = @{
    $old = '42ab4725acb664f6f47e5ae40fe5151aa8b9d2c1922c07601738ef8d49da5b90'
    $new = 'd1588a811555bae2803d1dfc2fdd6aeead86ef139f8e5bd6a92bda23db0810e6'
}
$programs = 'Network_Toolkit', 'Network_Toolkit_TextEditor', 'Network_Toolkit_Terminal'
$files = @{}
foreach ($version in $old, $new) {
    $package = "Network_Toolkit_$($version)_Update.zip"
    $url = "https://github.com/TechSavageWorks/network-toolkit/releases/download/v$version/$package"
    $zip = Join-Path $base $package
    Invoke-WebRequest -Uri $url -OutFile $zip -TimeoutSec 60
    if ((Get-FileDigest $zip) -cne $archives[$version]) { throw "Unexpected package for $version" }
    $folder = Join-Path $base $version
    Expand-Archive -LiteralPath $zip -DestinationPath $folder
    $files[$version] = @{}
    foreach ($program in $programs) {
        $image = Join-Path $folder "Network_Toolkit_$version/$($program)_$($version)_Windows_x64.exe"
        & "$PSScriptRoot/check-publisher.ps1" -Files $image
        $files[$version][$program] = $image
    }
    Write-Host "Checked package and three signed programs for $version."
}

function Test-PublishedRestart([string]$Name, [string]$Version, [switch]$NoHealth, [switch]$LockedTerminal) {
    $rollback = $NoHealth -or $LockedTerminal
    # Use the older signed set strictly as the failing candidate, outside
    # the release feed. No application downgrade is offered or committed.
    $candidate = if ($rollback) { $old } else { $new }
    $installed = if ($rollback) { $new } else { $old }
    $dir = Join-Path $base $Name
    New-PrivateFolder $dir
    $env:LOCALAPPDATA = Join-Path $dir 'cache'
    New-PrivateFolder $env:LOCALAPPDATA
    $root = $env:LOCALAPPDATA
    foreach ($part in 'NetworkToolkit-Setup', 'updates', (Get-TextDigest ($dir.ToLowerInvariant()))) {
        $root = Join-Path $root $part
        New-PrivateFolder $root
    }
    $stage = Join-Path $root ('.network-toolkit-update-' + [guid]::NewGuid().ToString('N').Substring(0,16))
    New-PrivateFolder $stage
    $data = Join-Path $dir 'Saved settings'
    New-PrivateFolder $data
    $marker = Join-Path $data 'keep.txt'
    [IO.File]::WriteAllText($marker, 'user data')
    $main = $programs[0]
    $target = Join-Path $dir "$main.exe"
    $installer = Join-Path $stage 'installer.exe'
    Copy-Item -LiteralPath $files[$Version][$main] -Destination $target
    Copy-Item -LiteralPath $target -Destination $installer
    Copy-Item -LiteralPath $files[$candidate][$main] -Destination (Join-Path $stage 'candidate.exe')
    $companions = foreach ($program in $programs[1..2]) {
        Copy-Item -LiteralPath $files[$installed][$program] -Destination (Join-Path $dir "$program.exe")
        Copy-Item -LiteralPath $files[$candidate][$program] -Destination (Join-Path $stage "candidate-$program.exe")
        @{
            target = "$program.exe"
            originalSHA256 = Get-FileDigest $files[$installed][$program]
            candidateSHA256 = Get-FileDigest $files[$candidate][$program]
        }
    }
    $helper = $null
    $held = $null
    # A disposable parent supplies the wait handle. The helper and the programs
    # under test are the unmodified release files.
    $parent = Start-Process -FilePath (Join-Path $PSHOME 'pwsh.exe') -WindowStyle Hidden -PassThru -ArgumentList '-NoProfile -NonInteractive -Command "Start-Sleep -Seconds 90"'
    try {
        $launch = @('--data-dir', $data)
        # A normal version query exits before showing a window. This tests the
        # real missing-health rollback path without modifying a signed file.
        if ($NoHealth) { $launch += '--version' }
        if ($LockedTerminal) {
            $held = [IO.File]::OpenRead((Join-Path $dir 'Network_Toolkit_Terminal.exe'))
        }
        $plan = @{
            target = "$main.exe"
            targetDir = $dir
            workingDir = $dir
            originalSHA256 = Get-FileDigest $target
            candidateSHA256 = Get-FileDigest $files[$candidate][$main]
            version = $candidate
            parentPID = $parent.Id
            nonce = [Convert]::ToHexString([Security.Cryptography.RandomNumberGenerator]::GetBytes(32)).ToLowerInvariant()
            args = $launch
            companions = @($companions)
        }
        $planPath = Join-Path $stage 'plan.json'
        [IO.File]::WriteAllText($planPath, ($plan | ConvertTo-Json -Depth 6 -Compress))
        $options = @('--apply-update', ('"' + $stage + '"'))
        if ($Version -eq $new) { $options += Get-FileDigest $planPath }
        $helper = Start-Process -FilePath $installer -WorkingDirectory $dir -WindowStyle Hidden -PassThru -ArgumentList $options
        Wait-ForEvidence 'helper handshake' { Test-Path -LiteralPath (Join-Path $stage 'helper-ready') } 45
        $parent.Kill()
        $parent.WaitForExit()
        $result = Join-Path $stage 'update-result.txt'
        if ($rollback) {
            $reason = if ($NoHealth) { 'exited before confirming startup' } else { 'Could not update the separate programs.+Network_Toolkit_Terminal' }
            Wait-ForEvidence 'confirmed restore' {
                (Test-Path -LiteralPath $result) -and
                    (Get-Content -LiteralPath $result -Raw) -match ($reason + '.+The previous executable was restored and restarted')
            } 185
            $expected = $installed
            if ($plan.originalSHA256 -ceq $plan.candidateSHA256) { throw 'Rollback needs distinct signed files.' }
            if (Test-Path -LiteralPath (Join-Path $stage 'ready')) { throw 'Startup unexpectedly committed.' }
            if ((Get-FileDigest (Join-Path $stage 'failed.exe')) -cne $plan.candidateSHA256) { throw 'Missing failed candidate.' }
        } else {
            if (!$helper.WaitForExit(185000) -or $helper.ExitCode -ne 0) { throw 'Signed helper failed to complete.' }
            Wait-ForEvidence 'retained previous executable' {
                $previous = Join-Path $root 'previous.exe'
                (Test-Path -LiteralPath $previous) -and (Get-FileDigest $previous) -ceq $plan.originalSHA256
            } 45
            $expected = $new
        }
        if (!$NoHealth) {
            Wait-ForEvidence 'visible native application at the installed path' {
                Get-Process -Name $main -ErrorAction SilentlyContinue | Where-Object { $_.Path -eq $target -and $_.MainWindowHandle -ne 0 }
            }
        }
        $mainHash = if ($rollback) { $plan.originalSHA256 } else { $plan.candidateSHA256 }
        if ((Get-FileDigest $target) -cne $mainHash) { throw 'Main executable mismatch.' }
        foreach ($program in $programs[1..2]) {
            if ((Get-FileDigest (Join-Path $dir "$program.exe")) -cne (Get-FileDigest $files[$expected][$program])) {
                throw "$program did not match $expected."
            }
        }
        if ([IO.File]::ReadAllText($marker) -cne 'user data') { throw 'Saved data changed.' }
        Write-Host "PASS $Name. Checked all three installed files and preserved data."
    } catch {
        foreach ($log in 'update-progress.txt', 'update-result.txt') {
            $path = Join-Path $stage $log
            if (Test-Path -LiteralPath $path) { Get-Content -LiteralPath $path -Tail 10 }
        }
        throw
    } finally {
        if ($held) { $held.Dispose() }
        foreach ($p in $parent, $helper) {
            if ($p -and !$p.HasExited) { $p.Kill(); $p.WaitForExit() }
        }
        Get-Process -Name $main -ErrorAction SilentlyContinue | Where-Object { $_.Path -eq $target } | ForEach-Object {
            $_.Kill()
            $_.WaitForExit()
        }
    }
}

Test-PublishedRestart 'upgrade' $old
Test-PublishedRestart 'repair' $new
Test-PublishedRestart 'no health' $new -NoHealth
Test-PublishedRestart 'locked terminal' $new -LockedTerminal
