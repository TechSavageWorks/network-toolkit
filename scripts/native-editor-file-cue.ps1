param([uint32]$OwnerProcessID,[string]$ExecutablePath,[string]$PlanFile,[string]$Evidence,[ValidateSet('NetworkToolkitNativeWindow','NetworkToolkit.WebView2.Window')][string]$WindowClass='NetworkToolkitNativeWindow')
$ErrorActionPreference='Stop'
if($env:RUNNER_ENVIRONMENT -ne 'github-hosted'){throw 'Hosted desktop required'}
Add-Type @'
using System;
using System.Runtime.InteropServices;
using System.Collections.Generic;
using System.Text;
public static class EditorCueInput {
 public delegate bool EnumWindow(IntPtr h,IntPtr p);
 [DllImport("user32.dll")] public static extern bool EnumWindows(EnumWindow callback,IntPtr p);
 [DllImport("user32.dll")] public static extern bool IsWindowVisible(IntPtr h);
 [DllImport("user32.dll",CharSet=CharSet.Unicode)] public static extern int GetClassName(IntPtr h,StringBuilder s,int n);
 public static IntPtr Find(uint pid,string cls){var found=new List<IntPtr>();EnumWindows((h,p)=>{uint owner;GetWindowThreadProcessId(h,out owner);var s=new StringBuilder(256);GetClassName(h,s,256);if(owner==pid&&IsWindowVisible(h)&&s.ToString()==cls)found.Add(h);return true;},IntPtr.Zero);if(found.Count!=1)throw new Exception("Expected one exact fixture HWND");return found[0];}
 [DllImport("user32.dll")] public static extern bool SetForegroundWindow(IntPtr h);
 [DllImport("user32.dll")] public static extern bool SetWindowPos(IntPtr h,IntPtr after,int x,int y,int w,int z,uint flags);
 [DllImport("user32.dll")] public static extern bool SetCursorPos(int x,int y);
 [DllImport("user32.dll")] public static extern bool ClientToScreen(IntPtr h,ref POINT p);
 [DllImport("user32.dll")] public static extern void mouse_event(uint f,uint x,uint y,uint d,UIntPtr e);
 [DllImport("user32.dll")] public static extern void keybd_event(byte key,byte scan,uint f,UIntPtr e);
 [DllImport("user32.dll")] public static extern uint GetWindowThreadProcessId(IntPtr h,out uint p);
 [StructLayout(LayoutKind.Sequential)] public struct POINT {public int X,Y;}
}
'@
$plan=Get-Content -LiteralPath $PlanFile -Raw|ConvertFrom-Json
$handle=[IntPtr]([long]$plan.hwnd)
if($handle -eq [IntPtr]::Zero){$handle=[EditorCueInput]::Find($OwnerProcessID,$WindowClass)}
$process=Get-Process -Id $OwnerProcessID
if([IO.Path]::GetFullPath($process.Path) -ne [IO.Path]::GetFullPath($ExecutablePath)){throw 'Fixture executable mismatch'}
[uint32]$actual=0
[void][EditorCueInput]::GetWindowThreadProcessId($handle,[ref]$actual)
if($actual -ne $OwnerProcessID){throw 'Fixture window owner mismatch'}
function Move-To($at){$p=New-Object EditorCueInput+POINT;$p.X=[int]$at.x;$p.Y=[int]$at.y;if(![EditorCueInput]::ClientToScreen($handle,[ref]$p)){throw 'Fixture point unavailable'};[void][EditorCueInput]::SetCursorPos($p.X,$p.Y)}
function Observe([string]$phase,[bool]$held){
 [IO.File]::WriteAllText((Join-Path $Evidence 'phase'),$phase)
 $ack=Join-Path $Evidence ($phase+'.observed')
 $until=[DateTime]::UtcNow.AddSeconds(8)
 while(!(Test-Path -LiteralPath $ack)){if([DateTime]::UtcNow -ge $until){throw ('No UI acknowledgement for '+$phase)};Start-Sleep -Milliseconds 30}
 $args=@('-NoProfile','-NonInteractive','-File',(Join-Path $PSScriptRoot 'native-file-cue-capture.ps1'),'-OwnerProcessID',$OwnerProcessID,'-ExecutablePath',$ExecutablePath,'-WindowClass',$WindowClass,'-OutputFile',(Join-Path $Evidence ($phase+'.png')))
 if($held){$args+='-Held'}
 & powershell.exe @args | Set-Content -LiteralPath (Join-Path $Evidence ($phase+'.json')) -Encoding UTF8
 if($LASTEXITCODE -ne 0){throw 'Exact fixture capture failed'}
}
# Keep the entire synthetic source row above the hosted taskbar. The default
# cascade position can put the remote listing below the visible desktop.
[void][EditorCueInput]::SetWindowPos($handle,[IntPtr]::Zero,0,0,0,0,0x0041)
[void][EditorCueInput]::SetForegroundWindow($handle)
Start-Sleep -Milliseconds 200
try{
 Move-To $plan.source;[EditorCueInput]::mouse_event(2,0,0,0,[UIntPtr]::Zero)
 Observe 'press' $true
 Move-To $plan.first;Observe 'held-first' $true
 Move-To $plan.second;Observe 'held-moved' $true
 [EditorCueInput]::keybd_event(27,0,0,[UIntPtr]::Zero);Start-Sleep -Milliseconds 100;[EditorCueInput]::keybd_event(27,0,2,[UIntPtr]::Zero)
 Observe 'escaped' $true
 [EditorCueInput]::mouse_event(4,0,0,0,[UIntPtr]::Zero)
 Observe 'cancelled' $false
 Move-To $plan.source;[EditorCueInput]::mouse_event(2,0,0,0,[UIntPtr]::Zero);Start-Sleep -Milliseconds 100
 Move-To $plan.first;Observe 'held-release' $true
 [EditorCueInput]::mouse_event(4,0,0,0,[UIntPtr]::Zero);Observe 'released' $false
}finally{[EditorCueInput]::mouse_event(4,0,0,0,[UIntPtr]::Zero)}
