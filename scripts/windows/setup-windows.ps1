# התקנה והפעלה ראשונה ב-Windows. מריצים בלחיצה כפולה על start.bat.
$ErrorActionPreference = "Stop"
[Console]::OutputEncoding = [Text.Encoding]::UTF8
Set-Location $PSScriptRoot
New-Item -ItemType Directory -Force -Path data | Out-Null

if (-not (Test-Path .env)) {
  Write-Host "ברוך הבא. המספר של וואטסאפ ביזנס (העוזר), בפורמט בינלאומי בלי פלוס, למשל 972501234567:"
  do { $p = (Read-Host "מספר") -replace '[^0-9]', '' } until ($p.Length -ge 10 -and $p.Length -le 15)
  @"
EXPECTED_PHONE=$p
READ_ONLY=1
ACTIVE_HOURS=07:00-23:00
DATA_DIR=data
"@ | Set-Content -Encoding ASCII .env
  Write-Host "נוצר .env במצב קריאה בלבד: שום הודעה לא תישלח."
}

Get-Content .env | ForEach-Object {
  if ($_ -match '^\s*([A-Z_]+)=([^#]*)') { [Environment]::SetEnvironmentVariable($Matches[1], $Matches[2].Trim()) }
}

Write-Host ""
Write-Host "עוד רגע יופיע קוד QR. בטלפון (וואטסאפ ביזנס של המספר החדש):"
Write-Host "הגדרות ← מכשירים מקושרים ← קישור מכשיר, וסרוק. אל תסרוק מהוואטסאפ האישי."
Write-Host ""
$exe = Get-ChildItem -Filter "bridge*.exe" | Sort-Object LastWriteTime -Descending | Select-Object -First 1
Write-Host "מריץ: $($exe.Name)"
& $exe.FullName
Write-Host "הגשר נעצר."
Read-Host "לחץ Enter לסגירה"
