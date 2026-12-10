param(
  [string]$Exe = "$PSScriptRoot\..\..\build\bin\efp-smoke.exe",
  [string]$Run = "$env:TEMP\efp-smoke",
  [string]$Script = "$PSScriptRoot\drive.js",
  [string]$WindowScript = "",
  [string]$Pick = "",
  [string[]]$AppArgs = @(),
  [switch]$Leave
)
# Runs the smoke build of the app (go tool wails build -tags smoke -o efp-smoke.exe)
# in demo mode with its own data folder, lets drive.js use the window as a
# person would, saves a picture of the window each time the script asks for
# one, and prints the report. A run that ends in a FAILED line has failed.
# -Script update.js drives an update of the app itself instead; see that file.
# -Script window.js opens a conversation in a window of its own: a picture is
# taken of every window of the app, the main window's under the name the
# script gives and the others' with "-window" added.
# -WindowScript runs a script in each window of one conversation as well, which
# reports into the same file: -Script effort.js -WindowScript effort-window.js
# changes the thinking level in each kind of window and checks the other.
# -Pick answers every folder dialog with that folder: -Script apps.js -Pick probe-app.
# A file saved from the panel (a copy of a file, a picture) goes into the run's
# "saved" folder, in place of the answer to a save dialog.
# A WINDOWS line pictures the main window and every other window of the app
# (shot.ps1 -All), such as the browser's pages in windows of their own, and
# prints where each is: -Script browser-profiles.js.
# -AppArgs are the app's own arguments: -Script background.js -AppArgs --background
# starts it as a sign-in does, with no window.
# -Leave leaves the app running at the end, to be tried on by hand: -Script
# schedules.js -Leave ends with Spark in the notification area.
# Every run starts as a first run: what the last one left in its data folder is dropped.
foreach ($old in "$Run\appdata", "$Run\shots", "$Run\saved") {
  if (Test-Path $old) { Remove-Item $old -Recurse -Force -Confirm:$false }
}
New-Item -ItemType Directory -Force "$Run\appdata", "$Run\shots", "$Run\saved" | Out-Null
$report = "$Run\report.txt"
if (Test-Path $report) { Remove-Item $report -Confirm:$false }
$env:APPDATA = "$Run\appdata"
$env:EFP_DESKTOP_SMOKE_SCRIPT = (Resolve-Path $Script).Path
$env:EFP_DESKTOP_SMOKE_WINDOW_SCRIPT = if ($WindowScript) { (Resolve-Path $WindowScript).Path } else { '' }
$env:EFP_DESKTOP_SMOKE_REPORT = $report
$env:EFP_DESKTOP_SMOKE_PICK = if ($Pick) { (Resolve-Path $Pick).Path } else { '' }
$env:EFP_DESKTOP_SMOKE_SAVE = "$Run\saved"
$proc = if ($AppArgs.Count) { Start-Process -FilePath $Exe -ArgumentList $AppArgs -PassThru } else { Start-Process -FilePath $Exe -PassThru }
$name = [IO.Path]::GetFileNameWithoutExtension($Exe)
$seen = 0
$deadline = (Get-Date).AddMinutes(10)
$done = $false
while (-not $done -and (Get-Date) -lt $deadline) {
  Start-Sleep -Milliseconds 400
  if (-not (Test-Path $report)) { continue }
  $lines = @(Get-Content $report -Encoding UTF8)
  for ($i = $seen; $i -lt $lines.Count; $i++) {
    $line = $lines[$i]
    if ($line -like 'SHOT *') {
      Start-Sleep -Milliseconds 700
      & "$PSScriptRoot\shot.ps1" -Name $name -Main $proc.Id -Out "$Run\shots\$($line.Substring(5)).png"
    }
    if ($line -like 'WINDOWS *') {
      Start-Sleep -Milliseconds 700
      & "$PSScriptRoot\shot.ps1" -Name $name -Main $proc.Id -All -Out "$Run\shots\$($line.Substring(8)).png"
    }
    if ($line -eq 'DONE') { $done = $true }
  }
  $seen = $lines.Count
}
if ($Leave) {
  if (Test-Path $report) { Get-Content $report -Encoding UTF8 } else { 'no report was written' }
  "left running: process $($proc.Id)"
  "pictures: $Run\shots"
  return
}
# The main window is closed as a person closes it, which leaves Spark in the
# notification area; then Spark is quit from its icon's menu, as a person
# quits it, and the windows of one conversation end with it.
Add-Type -Namespace SparkSmoke -Name Tray -MemberDefinition @'
[DllImport("user32.dll", CharSet = CharSet.Unicode)] public static extern IntPtr FindWindowEx(IntPtr parent, IntPtr after, string cls, string title);
[DllImport("user32.dll")] public static extern uint GetWindowThreadProcessId(IntPtr hwnd, out uint pid);
[DllImport("user32.dll")] public static extern bool PostMessage(IntPtr hwnd, uint msg, IntPtr w, IntPtr l);
'@
function Send-TrayQuit([int]$Id) {
  # Quit in the icon's menu (WM_COMMAND 2), to the icon's window of that process.
  $h = [IntPtr]::Zero
  while ($true) {
    $h = [SparkSmoke.Tray]::FindWindowEx([IntPtr]::Zero, $h, 'SparkTray', $null)
    if ($h -eq [IntPtr]::Zero) { return $false }
    $owner = [uint32]0
    [void][SparkSmoke.Tray]::GetWindowThreadProcessId($h, [ref]$owner)
    if ($owner -eq $Id) { return [SparkSmoke.Tray]::PostMessage($h, 0x0111, [IntPtr]2, [IntPtr]::Zero) }
  }
}
# A script may have ended Spark itself (tray.js quits from the question on closing).
if (-not $proc.HasExited) { $proc.CloseMainWindow() | Out-Null }
$until = (Get-Date).AddSeconds(10)
$quit = $false
while (-not $quit -and (Get-Date) -lt $until) { Start-Sleep -Milliseconds 300; $quit = Send-TrayQuit $proc.Id }
"quit from the icon's menu: $quit"
$until = (Get-Date).AddSeconds(10)
while ((Get-Process -Name $name -ErrorAction SilentlyContinue) -and (Get-Date) -lt $until) { Start-Sleep -Milliseconds 300 }
$left = @(Get-Process -Name $name -ErrorAction SilentlyContinue)
"still running 10 s after Quit: $($left.Count)"
$left | Stop-Process -Force -ErrorAction SilentlyContinue
if (Test-Path $report) { Get-Content $report -Encoding UTF8 } else { 'no report was written' }
"pictures: $Run\shots"
