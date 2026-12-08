param(
 [Parameter(Mandatory=$true)][uint32]$OwnerProcessID,
 [Parameter(Mandatory=$true)][string]$ExecutablePath,
 [Parameter(Mandatory=$true)][string]$OutputFile,
 [ValidateSet('NetworkToolkitNativeWindow','NetworkToolkit.WebView2.Window')][string]$WindowClass,
 [switch]$Held
)
# Hosted synthetic fixtures only. Capture the visible client of the exact
# supplied PID/executable/class and the actual cursor as a separate image.
$ErrorActionPreference='Stop'
if($env:RUNNER_ENVIRONMENT -ne 'github-hosted'){throw 'Cue screenshots require a GitHub-hosted desktop'}
Add-Type -AssemblyName System.Drawing
Add-Type -AssemblyName System.Windows.Forms
Add-Type @'
using System;
using System.Collections.Generic;
using System.Runtime.InteropServices;
using System.Text;
public static class FileCueCapture {
 public delegate bool EnumWindow(IntPtr h,IntPtr p);
 [DllImport("user32.dll")] public static extern bool EnumWindows(EnumWindow callback,IntPtr p);
 [DllImport("user32.dll")] public static extern bool IsWindowVisible(IntPtr h);
 [DllImport("user32.dll")] public static extern uint GetWindowThreadProcessId(IntPtr h,out uint p);
 [DllImport("user32.dll",CharSet=CharSet.Unicode)] public static extern int GetClassName(IntPtr h,StringBuilder s,int n);
 [DllImport("user32.dll")] public static extern bool GetClientRect(IntPtr h,out RECT r);
 [DllImport("user32.dll")] public static extern bool ClientToScreen(IntPtr h,ref POINT p);
 [DllImport("user32.dll")] public static extern short GetAsyncKeyState(int key);
 [DllImport("user32.dll")] public static extern bool GetCursorInfo(ref CURSORINFO info);
 [DllImport("user32.dll",SetLastError=true)] public static extern bool DrawIconEx(IntPtr dc,int x,int y,IntPtr icon,int w,int h,uint step,IntPtr brush,uint flags);
 [DllImport("user32.dll",SetLastError=true)] public static extern IntPtr CopyIcon(IntPtr icon);
 [DllImport("user32.dll")] public static extern bool DestroyIcon(IntPtr icon);
 [StructLayout(LayoutKind.Sequential)] public struct RECT {public int Left,Top,Right,Bottom;}
 [StructLayout(LayoutKind.Sequential)] public struct POINT {public int X,Y;}
 [StructLayout(LayoutKind.Sequential)] public struct CURSORINFO {public int cbSize; public int flags; public IntPtr cursor; public POINT point;}
 public static IntPtr Find(uint pid,string cls){var found=new List<IntPtr>();EnumWindows((h,p)=>{uint owner;GetWindowThreadProcessId(h,out owner);var s=new StringBuilder(256);GetClassName(h,s,256);if(owner==pid&&IsWindowVisible(h)&&s.ToString()==cls)found.Add(h);return true;},IntPtr.Zero);if(found.Count!=1)throw new Exception("Expected one exact fixture HWND");return found[0];}
}
'@
$process=Get-Process -Id $OwnerProcessID
if([IO.Path]::GetFullPath($process.Path) -ne [IO.Path]::GetFullPath($ExecutablePath)){throw 'Fixture identity changed'}
$handle=[FileCueCapture]::Find($OwnerProcessID,$WindowClass)
$r=New-Object FileCueCapture+RECT
$p=New-Object FileCueCapture+POINT
if(![FileCueCapture]::GetClientRect($handle,[ref]$r) -or ![FileCueCapture]::ClientToScreen($handle,[ref]$p)){throw 'Cannot locate fixture client'}
$client=New-Object Drawing.Rectangle($p.X,$p.Y,($r.Right-$r.Left),($r.Bottom-$r.Top))
$clip=[Drawing.Rectangle]::Intersect($client,[Windows.Forms.Screen]::PrimaryScreen.Bounds)
if($clip.Width -lt 100 -or $clip.Height -lt 100){throw 'Fixture client is not visible'}
$down=([FileCueCapture]::GetAsyncKeyState(1) -band 0x8000) -ne 0
if($Held -and !$down){throw 'Button was released before held-state capture'}
$bitmap=New-Object Drawing.Bitmap($clip.Width,$clip.Height)
$graphics=[Drawing.Graphics]::FromImage($bitmap)
try {
 $graphics.CopyFromScreen($clip.Location,[Drawing.Point]::Empty,$clip.Size)
 if(Test-Path -LiteralPath $OutputFile){throw 'Refusing to replace evidence'}
 $bitmap.Save($OutputFile,[Drawing.Imaging.ImageFormat]::Png)
} finally {$graphics.Dispose();$bitmap.Dispose()}
$cursor=New-Object FileCueCapture+CURSORINFO
$cursor.cbSize=[Runtime.InteropServices.Marshal]::SizeOf($cursor)
if(![FileCueCapture]::GetCursorInfo([ref]$cursor)){throw 'Cannot observe Windows cursor'}
@{held=$down;windowClass=$WindowClass;capture='visible exact fixture client crop';clip=@($clip.X,$clip.Y,$clip.Width,$clip.Height);cursor=@($cursor.point.X,$cursor.point.Y);cursorFlags=$cursor.flags;cursorSuppressed=($cursor.flags -band 2) -ne 0;cursorVisible=($cursor.flags -band 1) -ne 0;cursorHandle=$cursor.cursor.ToInt64()}|ConvertTo-Json -Compress
if($cursor.cursor -eq [IntPtr]::Zero -or ($cursor.flags -band 1) -eq 0){
 if($OutputFile -match 'held-ole-'){throw ('Windows OLE cursor was not visible (flags={0}; handle={1})' -f $cursor.flags,$cursor.cursor.ToInt64())}
 exit
}
$icon=[FileCueCapture]::CopyIcon($cursor.cursor)
if($icon -eq [IntPtr]::Zero){throw ('Cannot copy observed cursor: '+[Runtime.InteropServices.Marshal]::GetLastWin32Error())}
$bitmap=New-Object Drawing.Bitmap(48,48)
$graphics=[Drawing.Graphics]::FromImage($bitmap)
try {
 $graphics.Clear([Drawing.Color]::White)
 $dc=$graphics.GetHdc()
 try {if(![FileCueCapture]::DrawIconEx($dc,4,4,$icon,32,32,0,[IntPtr]::Zero,3)){throw ('Cannot draw observed Windows cursor: '+[Runtime.InteropServices.Marshal]::GetLastWin32Error())}}finally{$graphics.ReleaseHdc($dc)}
 $bitmap.Save(($OutputFile+'.cursor.png'),[Drawing.Imaging.ImageFormat]::Png)
} finally {$graphics.Dispose();$bitmap.Dispose();[void][FileCueCapture]::DestroyIcon($icon)}
