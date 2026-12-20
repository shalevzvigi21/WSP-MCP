# מחבר את Claude Desktop לגשר. מריצים בלחיצה כפולה על setup-mcp.bat, אחרי שהגשר כבר רץ ונסרק.
$ErrorActionPreference = "Stop"
[Console]::OutputEncoding = [Text.Encoding]::UTF8
Set-Location $PSScriptRoot

# 1. uv (מנהל חבילות של פייתון)
if (-not (Get-Command uv -ErrorAction SilentlyContinue)) {
  Write-Host "חסר uv. מתקין דרך winget (תאושר בחלון שיופיע)..."
  winget install --id astral-sh.uv -e --accept-source-agreements --accept-package-agreements
  $env:Path = [Environment]::GetEnvironmentVariable("Path","User") + ";" + [Environment]::GetEnvironmentVariable("Path","Machine")
  if (-not (Get-Command uv -ErrorAction SilentlyContinue)) { Write-Host "ההתקנה הסתיימה. סגור והפעל שוב את הסקריפט."; Read-Host "Enter"; exit }
}
uv sync --frozen --no-dev

# 2. איפה נמצאים נתוני הגשר (קובץ הטוקן)
$shared = Join-Path $env:ProgramData "ClaudeWhatsApp\data"
if (Test-Path (Join-Path $shared "token")) { $bridgeData = $shared; Write-Host "נמצאה התקנה משותפת: $shared" } else {
  $bridgeData = Read-Host "הדבק את הנתיב המלא לתיקייה data של הגשר (למשל C:\\Users\\...\\allwork-windows-...\\data)"
  if (-not (Test-Path (Join-Path $bridgeData "token"))) { Write-Host "לא נמצא קובץ token בתיקייה הזו. ודא שהגשר רץ לפחות פעם אחת."; Read-Host "Enter"; exit }
}

$entry = [ordered]@{
  command = "uv"
  args    = @("--directory", $PSScriptRoot, "run", "--frozen", "--no-dev", "server.py", "--read-only")
  env     = [ordered]@{ DATA_DIR = $bridgeData; BRIDGE_URL = "http://127.0.0.1:8765" }
}
$cfgPath = Join-Path $env:APPDATA "Claude\claude_desktop_config.json"
Write-Host ""
Write-Host "הקובץ שיעודכן: $cfgPath"
Write-Host "ייווצר גיבוי לפני כל שינוי. השרת יוגדר במצב קריאה בלבד (--read-only)."
if ((Read-Host "להוסיף את החיבור אוטומטית? (כן/לא)") -ne "כן") {
  Write-Host "בסדר. הדבק ידנית בתוך mcpServers:"
  Write-Host ('"whatsapp": ' + ($entry | ConvertTo-Json -Depth 5))
  Read-Host "Enter"; exit
}
if (Test-Path $cfgPath) {
  Copy-Item $cfgPath "$cfgPath.bak-$(Get-Date -Format yyyyMMdd-HHmmss)"
  $cfg = Get-Content $cfgPath -Raw -Encoding UTF8 | ConvertFrom-Json
} else {
  New-Item -ItemType Directory -Force -Path (Split-Path $cfgPath) | Out-Null
  $cfg = [pscustomobject]@{}
}
if (-not $cfg.PSObject.Properties["mcpServers"]) { $cfg | Add-Member -NotePropertyName mcpServers -NotePropertyValue ([pscustomobject]@{}) }
$cfg.mcpServers | Add-Member -NotePropertyName whatsapp -NotePropertyValue ([pscustomobject]$entry) -Force
[IO.File]::WriteAllText($cfgPath, ($cfg | ConvertTo-Json -Depth 10), (New-Object Text.UTF8Encoding($false)))
Write-Host "נוסף. סגור את Claude Desktop לגמרי (גם מהאזור ליד השעון) ופתח מחדש."
Read-Host "Enter לסגירה"
