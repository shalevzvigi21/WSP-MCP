# הרצה מקומית ב-Windows. קודם: העתק .env.example ל-.env ומלא EXPECTED_PHONE.
$ErrorActionPreference = "Stop"
Set-Location "$PSScriptRoot\..\bridge"
Get-Content ..\.env -ErrorAction SilentlyContinue | ForEach-Object {
  if ($_ -match '^\s*([A-Z_]+)=([^#]*)') { [Environment]::SetEnvironmentVariable($Matches[1], $Matches[2].Trim()) }
}
go run .
