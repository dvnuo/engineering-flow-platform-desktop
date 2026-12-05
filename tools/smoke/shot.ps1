param([string]$Name, [string]$Out, [int]$Main = 0)
# A picture of each window of the app: the main window's at $Out, any other's
# (a conversation in a window of its own) beside it, named after its process.
Add-Type -ReferencedAssemblies System.Drawing -TypeDefinition @"
using System; using System.Drawing; using System.Runtime.InteropServices;
public static class Cap {
  [DllImport("user32.dll")] static extern bool GetWindowRect(IntPtr h, out RECT r);
  [DllImport("user32.dll")] static extern bool PrintWindow(IntPtr h, IntPtr dc, uint flags);
  [StructLayout(LayoutKind.Sequential)] public struct RECT { public int L, T, R, B; }
  public static void Save(IntPtr h, string path) {
    RECT r; GetWindowRect(h, out r);
    using (var bmp = new Bitmap(r.R - r.L, r.B - r.T)) {
      using (var g = Graphics.FromImage(bmp)) { IntPtr dc = g.GetHdc(); PrintWindow(h, dc, 2); g.ReleaseHdc(dc); }
      bmp.Save(path, System.Drawing.Imaging.ImageFormat.Png);
    }
  }
}
"@
$windows = @(Get-Process -Name $Name -ErrorAction SilentlyContinue | Where-Object { $_.MainWindowHandle -ne 0 })
foreach ($p in $windows) {
  if ($p.Id -eq $Main -or ($Main -eq 0 -and $p -eq $windows[0])) { [Cap]::Save($p.MainWindowHandle, $Out) }
  else { [Cap]::Save($p.MainWindowHandle, ($Out -replace '\.png$', "-window-$($p.Id).png")) }
}
