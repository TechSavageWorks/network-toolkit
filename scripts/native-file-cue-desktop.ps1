param([ValidateSet('Prepare','Restore')][string]$Mode,[Parameter(Mandatory=$true)][string]$StateFile)
$ErrorActionPreference='Stop'
if($env:RUNNER_ENVIRONMENT -ne 'github-hosted'){throw 'Synthetic cue desktop setup is hosted-only'}
# A hosted VM can have no mouse hardware, which hides all system cursors.
# Enable Windows Mouse Keys for this disposable test session; never choose or
# replace a cursor image. OLE still selects Copy/no-drop. Restore exact state.
# https://learn.microsoft.com/windows/win32/api/winuser/ns-winuser-mousekeys
Add-Type @'
using System;
using System.Runtime.InteropServices;
public static class CueDesktop {
 [StructLayout(LayoutKind.Sequential)] public struct MOUSEKEYS {public uint cbSize,dwFlags,iMaxSpeed,iTimeToMaxSpeed,iCtrlSpeed,dwReserved1,dwReserved2;}
 [DllImport("user32.dll",SetLastError=true)] public static extern bool SystemParametersInfo(uint action,uint size,ref MOUSEKEYS value,uint flags);
 [DllImport("user32.dll")] public static extern int GetSystemMetrics(int index);
}
'@
$state=New-Object CueDesktop+MOUSEKEYS
$state.cbSize=[Runtime.InteropServices.Marshal]::SizeOf($state)
if($Mode -eq 'Prepare'){
 if(Test-Path -LiteralPath $StateFile){throw 'Refusing to overwrite desktop state'}
 if(![CueDesktop]::SystemParametersInfo(0x36,$state.cbSize,[ref]$state,0)){throw 'Cannot read hosted Mouse Keys state'}
 $state|ConvertTo-Json|Set-Content -LiteralPath $StateFile -Encoding UTF8
 $state.dwFlags=$state.dwFlags -bor 1
}else{
 $saved=Get-Content -LiteralPath $StateFile -Raw|ConvertFrom-Json
 foreach($name in @('dwFlags','iMaxSpeed','iTimeToMaxSpeed','iCtrlSpeed','dwReserved1','dwReserved2')){$state.$name=[uint32]$saved.$name}
}
if(![CueDesktop]::SystemParametersInfo(0x37,$state.cbSize,[ref]$state,0)){throw 'Cannot apply hosted Mouse Keys state'}
@{mode=$Mode;mousePresent=[CueDesktop]::GetSystemMetrics(19);mouseKeysFlags=$state.dwFlags;cursorShapes='unchanged; Windows OLE owns feedback'}|ConvertTo-Json -Compress
