param([string]$Name, [string]$Out, [int]$Main = 0, [switch]$All)
# A picture of each window of the app: the main window's at $Out, any other's
# (a conversation in a window of its own) beside it, named after its process.
# -All also pictures every other visible window of the process $Main, numbered
# after $Out: the browser's pages in windows of their own.
Add-Type -ReferencedAssemblies System.Drawing -TypeDefinition @"
using System; using System.Collections.Generic; using System.Drawing; using System.Runtime.InteropServices;
public static class Cap {
  [DllImport("user32.dll")] static extern bool GetWindowRect(IntPtr h, out RECT r);
  [DllImport("user32.dll")] static extern bool PrintWindow(IntPtr h, IntPtr dc, uint flags);
  [DllImport("user32.dll")] static extern bool IsWindowVisible(IntPtr h);
  [DllImport("user32.dll")] static extern uint GetWindowThreadProcessId(IntPtr h, out uint pid);
  delegate bool EnumProc(IntPtr h, IntPtr l);
  [DllImport("user32.dll")] static extern bool EnumWindows(EnumProc f, IntPtr l);
  [StructLayout(LayoutKind.Sequential)] public struct RECT { public int L, T, R, B; }
  public static void Save(IntPtr h, string path) {
    RECT r; GetWindowRect(h, out r);
    using (var bmp = new Bitmap(r.R - r.L, r.B - r.T)) {
      using (var g = Graphics.FromImage(bmp)) { IntPtr dc = g.GetHdc(); PrintWindow(h, dc, 2); g.ReleaseHdc(dc); }
      bmp.Save(path, System.Drawing.Imaging.ImageFormat.Png);
    }
  }
  public static string Others(uint pid, IntPtr main, string path) {
    var found = new List<IntPtr>();
    EnumWindows((h, l) => { uint p; GetWindowThreadProcessId(h, out p); RECT r; GetWindowRect(h, out r);
      if (p == pid && h != main && IsWindowVisible(h) && r.R - r.L > 200 && r.B - r.T > 200) found.Add(h); return true; }, IntPtr.Zero);
    var said = new List<string>();
    for (int i = 0; i < found.Count; i++) {
      RECT r; GetWindowRect(found[i], out r);
      Save(found[i], path.Replace(".png", "-" + (i + 1) + ".png"));
      said.Add(string.Format("{0},{1} {2}x{3}", r.L, r.T, r.R - r.L, r.B - r.T));
    }
    return string.Join("; ", said);
  }
}
"@
$windows = @(Get-Process -Name $Name -ErrorAction SilentlyContinue | Where-Object { $_.MainWindowHandle -ne 0 })
foreach ($p in $windows) {
  if ($p.Id -eq $Main -or ($Main -eq 0 -and $p -eq $windows[0])) { [Cap]::Save($p.MainWindowHandle, $Out) }
  else { [Cap]::Save($p.MainWindowHandle, ($Out -replace '\.png$', "-window-$($p.Id).png")) }
}
if ($All -and $Main -ne 0) {
  $handle = (Get-Process -Id $Main).MainWindowHandle # ($main would be $Main: names ignore case)
  "other windows: " + [Cap]::Others([uint32]$Main, $handle, $Out)
}
