# מתקין משימה מתוזמנת ב-Windows: הגשר עולה בכניסה למחשב ומופעל מחדש אם נפל.
# הרצה: PowerShell כמנהל, אחרי שהצימוד (QR) כבר בוצע פעם אחת ידנית.
$ErrorActionPreference = "Stop"
$root = (Resolve-Path "$PSScriptRoot\..").Path
$action = New-ScheduledTaskAction -Execute "powershell.exe" -Argument "-NoProfile -WindowStyle Hidden -File `"$root\scripts\start-bridge.ps1`""
$trigger = @((New-ScheduledTaskTrigger -AtLogOn), (New-ScheduledTaskTrigger -Daily -At 7:00))
$settings = New-ScheduledTaskSettingsSet -StartWhenAvailable -WakeToRun -RestartCount 5 -RestartInterval (New-TimeSpan -Minutes 1) -ExecutionTimeLimit ([TimeSpan]::Zero)
Register-ScheduledTask -TaskName "ClaudeWhatsAppBridge" -Action $action -Trigger $trigger -Settings $settings -Force
Write-Host "הותקן. להסרה: Unregister-ScheduledTask -TaskName ClaudeWhatsAppBridge"
Write-Host "טיפ: כדי שהמחשב לא יירדם בשעות העבודה: powercfg /change standby-timeout-ac 0  (ובמחשב נייד: הגדרות מכסה ← לא לעשות כלום)"
