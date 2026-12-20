# התקנה משותפת לכל משתמשי Windows במחשב: גשר אחד שרץ ברקע מרגע שהמחשב נדלק, גם בלי שמישהו מחובר.
# מריצים דרך install-shared.bat. דורש הרשאת מנהל (יבקש אישור).
$ErrorActionPreference = "Stop"
[Console]::OutputEncoding = [Text.Encoding]::UTF8
Set-Location $PSScriptRoot

$isAdmin = ([Security.Principal.WindowsPrincipal][Security.Principal.WindowsIdentity]::GetCurrent()).IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)
if (-not $isAdmin) {
  Start-Process powershell -Verb RunAs -ArgumentList "-NoProfile -ExecutionPolicy Bypass -File `"$PSCommandPath`""
  exit
}

$base = Join-Path $env:ProgramData "ClaudeWhatsApp"
$bin  = Join-Path $base "bin"
$data = Join-Path $base "data"
$taskName = "ClaudeWhatsAppBridge"

$exeSrc = Get-ChildItem -Filter "bridge*.exe" | Sort-Object LastWriteTime -Descending | Select-Object -First 1
if (-not $exeSrc) { throw "לא נמצא bridge*.exe בתיקייה הזו." }

# אם גשר ישן רץ (למשל חלון start.bat פתוח), חייבים לסגור אותו לפני המעבר.
if (Get-Process | Where-Object { $_.ProcessName -like "bridge*" }) {
  Write-Host "נמצא גשר שרץ כרגע. סגור את חלון ה-start.bat (Ctrl+C) ואז לחץ Enter."
  Read-Host | Out-Null
}
if (Get-ScheduledTask -TaskName $taskName -ErrorAction SilentlyContinue) {
  Stop-ScheduledTask -TaskName $taskName -ErrorAction SilentlyContinue
}

New-Item -ItemType Directory -Force -Path $bin, $data | Out-Null
Get-ChildItem $bin -Filter "bridge*.exe" -ErrorAction SilentlyContinue | Remove-Item -Force
Copy-Item $exeSrc.FullName $bin
$exeName = $exeSrc.Name

# הרשאות: מנהלים ו-SYSTEM מלא, ורק המשתמשים שתבחר יכולים לקרוא ולכתוב. אחרים במחשב לא רואים את ההודעות.
Write-Host ""
Write-Host "משתמשי Windows במחשב:"
Get-LocalUser | Where-Object Enabled | ForEach-Object { Write-Host "  - $($_.Name)" }
$users = (Read-Host "שמות המשתמשים שיקבלו גישה, מופרדים בפסיק (Enter = רק $env:USERNAME)").Split(",") |
         ForEach-Object { $_.Trim() } | Where-Object { $_ }
if (-not $users) { $users = @($env:USERNAME) }
foreach ($u in $users) { if (-not (Get-LocalUser -Name $u -ErrorAction SilentlyContinue)) { throw "המשתמש '$u' לא קיים במחשב." } }
icacls $base /inheritance:r | Out-Null
icacls $base /grant "*S-1-5-18:(OI)(CI)F" "*S-1-5-32-544:(OI)(CI)F" | Out-Null
foreach ($u in $users) { icacls $base /grant "${u}:(OI)(CI)M" | Out-Null }

# העברת נתונים קיימים (כדי לא לסרוק QR מחדש)
$old = Read-Host "נתיב לתיקיית data הישנה להעברה (Enter = אין, אסרוק QR חדש)"
if ($old) {
  if (-not (Test-Path (Join-Path $old "session.db"))) { throw "בתיקייה הזו אין session.db." }
  Copy-Item (Join-Path $old "*") $data -Recurse -Force
  Write-Host "הנתונים הועתקו. את התיקייה הישנה אפשר למחוק אחרי שמוודאים שהכול עובד."
}

# הגדרות
$envPath = Join-Path $base ".env"
if (-not (Test-Path $envPath)) {
  do { $p = (Read-Host "מספר העוזר, ספרות בלבד בפורמט בינלאומי") -replace '[^0-9]', '' } until ($p.Length -ge 10 -and $p.Length -le 15)
  @"
EXPECTED_PHONE=$p
READ_ONLY=1
ACTIVE_HOURS=07:00-23:00
DATA_DIR=$data
"@ | Set-Content -Encoding ASCII $envPath
}

# סקריפט ההרצה שהמשימה תריץ: טוען הגדרות ומפעיל מחדש אם הגשר נפל
@"
`$ErrorActionPreference = 'Continue'
Get-Content '$envPath' | ForEach-Object { if (`$_ -match '^\s*([A-Z_]+)=([^#]*)') { [Environment]::SetEnvironmentVariable(`$Matches[1], `$Matches[2].Trim()) } }
while (`$true) {
  & '$bin\$exeName' *>> '$base\bridge.log'
  Start-Sleep -Seconds 15
}
"@ | Set-Content -Encoding UTF8 (Join-Path $base "run-bridge.ps1")

# צימוד ראשון (QR) אם אין סשן
if (-not (Test-Path (Join-Path $data "session.db"))) {
  Write-Host ""
  Write-Host "צימוד ראשון: ייפתח חלון חדש עם QR. סרוק מ-WhatsApp Business (מכשירים מקושרים). אחרי 'החיבור הושלם' סגור את החלון החדש, וההתקנה תמשיך כאן."
  Get-Content $envPath | ForEach-Object { if ($_ -match '^\s*([A-Z_]+)=([^#]*)') { [Environment]::SetEnvironmentVariable($Matches[1], $Matches[2].Trim()) } }
  Start-Process -FilePath (Join-Path $bin $exeName) -Wait
}

# משימה מתוזמנת: עולה עם המחשב, בלי תלות במי מחובר
$action    = New-ScheduledTaskAction -Execute "powershell.exe" -Argument "-NoProfile -ExecutionPolicy Bypass -WindowStyle Hidden -File `"$base\run-bridge.ps1`""
$trigger   = New-ScheduledTaskTrigger -AtStartup
$principal = New-ScheduledTaskPrincipal -UserId "SYSTEM" -LogonType ServiceAccount -RunLevel Highest
$settings  = New-ScheduledTaskSettingsSet -StartWhenAvailable -RestartCount 5 -RestartInterval (New-TimeSpan -Minutes 1) -ExecutionTimeLimit ([TimeSpan]::Zero)
Register-ScheduledTask -TaskName $taskName -Action $action -Trigger $trigger -Principal $principal -Settings $settings -Force | Out-Null
Start-ScheduledTask -TaskName $taskName
Start-Sleep -Seconds 8

try {
  $r = Invoke-WebRequest -UseBasicParsing http://127.0.0.1:8765/healthz
  Write-Host "הגשר רץ ברקע ($($r.Content))."
} catch { Write-Host "הגשר עדיין לא ענה. בדוק את $base\bridge.log" }
Write-Host ""
Write-Host "הושלם. נתונים והטוקן: $data"
Write-Host "עכשיו בכל משתמש Windows בנפרד: לחלץ את חבילת ה-MCP ולהריץ setup-mcp.bat, ולהדביק את הנתיב $data"
Read-Host "Enter לסגירה"
