# מסיר את המשימה ברקע. את הנתונים (C:\ProgramData\ClaudeWhatsApp) לא מוחק, כדי לא לאבד הודעות.
$isAdmin = ([Security.Principal.WindowsPrincipal][Security.Principal.WindowsIdentity]::GetCurrent()).IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)
if (-not $isAdmin) { Start-Process powershell -Verb RunAs -ArgumentList "-NoProfile -ExecutionPolicy Bypass -File `"$PSCommandPath`""; exit }
Stop-ScheduledTask -TaskName ClaudeWhatsAppBridge -ErrorAction SilentlyContinue
Unregister-ScheduledTask -TaskName ClaudeWhatsAppBridge -Confirm:$false -ErrorAction SilentlyContinue
Get-Process | Where-Object { $_.ProcessName -like "bridge*" } | Stop-Process -Force -ErrorAction SilentlyContinue
Write-Host "הוסר. הנתונים נשארו ב-$env:ProgramData\ClaudeWhatsApp"
Read-Host "Enter"
