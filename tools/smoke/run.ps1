param(
  [string]$Exe = "$PSScriptRoot\..\..\build\bin\efp-smoke.exe",
  [string]$Run = "$env:TEMP\efp-smoke",
  [string]$Script = "$PSScriptRoot\drive.js",
  [string]$WindowScript = "",
  [string]$Pick = "",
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
# -Leave leaves the app running at the end, to be tried on by hand: -Script
# schedules.js -Leave ends with Spark in the notification area.
# Every run starts as a first run: what the last one left in its data folder is dropped.
foreach ($old in "$Run\appdata", "$Run\shots") {
  if (Test-Path $old) { Remove-Item $old -Recurse -Force -Confirm:$false }
}
New-Item -ItemType Directory -Force "$Run\appdata", "$Run\shots" | Out-Null
$report = "$Run\report.txt"
if (Test-Path $report) { Remove-Item $report -Confirm:$false }
$env:APPDATA = "$Run\appdata"
$env:EFP_DESKTOP_SMOKE_SCRIPT = (Resolve-Path $Script).Path
$env:EFP_DESKTOP_SMOKE_WINDOW_SCRIPT = if ($WindowScript) { (Resolve-Path $WindowScript).Path } else { '' }
$env:EFP_DESKTOP_SMOKE_REPORT = $report
$env:EFP_DESKTOP_SMOKE_PICK = if ($Pick) { (Resolve-Path $Pick).Path } else { '' }
$proc = Start-Process -FilePath $Exe -PassThru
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
# The main window is closed as a person closes it; the windows of one
# conversation end with it.
$proc.CloseMainWindow() | Out-Null
$until = (Get-Date).AddSeconds(10)
while ((Get-Process -Name $name -ErrorAction SilentlyContinue) -and (Get-Date) -lt $until) { Start-Sleep -Milliseconds 300 }
$left = @(Get-Process -Name $name -ErrorAction SilentlyContinue)
"still running 10 s after the main window was closed: $($left.Count)"
$left | Stop-Process -Force -ErrorAction SilentlyContinue
if (Test-Path $report) { Get-Content $report -Encoding UTF8 } else { 'no report was written' }
"pictures: $Run\shots"
