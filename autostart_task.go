package main

import (
	"fmt"

	"vrtx/internal/apppaths"
	"vrtx/internal/launch"
)

// autoStartScript 生成注册开机自启任务的 PowerShell 脚本，任务直接启动无界面核心。
func autoStartScript() string {
	return fmt.Sprintf(`
$ErrorActionPreference = 'Stop'
$exe = $env:VRTX_TASK_EXE
$user = "$env:USERDOMAIN\$env:USERNAME"
$action = New-ScheduledTaskAction -Execute $exe -Argument '%s'
$trigger = New-ScheduledTaskTrigger -AtLogOn -User $user
$trigger.Delay = 'PT10S'
$principal = New-ScheduledTaskPrincipal -UserId $user -LogonType Interactive -RunLevel Highest
$settings = New-ScheduledTaskSettingsSet -AllowStartIfOnBatteries -DontStopIfGoingOnBatteries -ExecutionTimeLimit (New-TimeSpan -Seconds 0)
Register-ScheduledTask -TaskName '%s' -Action $action -Trigger $trigger -Principal $principal -Settings $settings -Force | Out-Null
`, launch.CoreArg, apppaths.AutoStartTaskName)
}
