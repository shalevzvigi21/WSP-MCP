# מתקין משימה מתוזמנת ב-Windows: הגשר עולה בכניסה למחשב ומופעל מחדש אם נפל.
# הרצה: PowerShell כמנהל, אחרי שהצימוד (QR) כבר בוצע פעם אחת ידנית.
$ErrorActionPreference = "Stop"
$root = (Resolve-Path "$PSScriptRoot\..").Path
$action = New-ScheduledTaskAction -Execute "powershell.exe" -Argument "-NoProfile -WindowStyle Hidden -File `"$root\scripts\start-bridge.ps1`""
$trigger = New-ScheduledTaskTrigger -AtLogOn
$settings = New-ScheduledTaskSettingsSet -RestartCount 5 -RestartInterval (New-TimeSpan -Minutes 1) -ExecutionTimeLimit ([TimeSpan]::Zero)
Register-ScheduledTask -TaskName "ClaudeWhatsAppBridge" -Action $action -Trigger $trigger -Settings $settings -Force
Write-Host "הותקן. להסרה: Unregister-ScheduledTask -TaskName ClaudeWhatsAppBridge"
