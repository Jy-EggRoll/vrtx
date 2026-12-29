//go:build windows

package main

import (
	"fmt"
	"os"
	"os/exec"

	"vrtx/internal/apppaths"
	"vrtx/internal/launch"
)

const taskName = apppaths.AutoStartTaskName

type autostartState int

const (
	autostartOff autostartState = iota
	autostartOn
)

// VRTX 主程序带有管理员清单。若改用 NSGo 写普通 HKCU Run 项，Windows 会在每次
// 登录时弹出 UAC，并失去现有任务计划器中的电池供电规则，因此自启动仍由本文件
// 管理；NSGo 只接管应用运行期间的生命周期。
func detectAutoStart() autostartState {
	cmd := exec.Command("schtasks", "/query", "/TN", taskName)
	launch.HideWindow(cmd)
	if cmd.Run() == nil {
		return autostartOn
	}
	return autostartOff
}

func setAutoStart(on bool) error {
	if on {
		return enableAutoStart()
	}
	return disableAutoStart()
}

// repairAutoStartTask 在任务已存在时把它重写为指向当前可执行文件。
func repairAutoStartTask() {
	if detectAutoStart() != autostartOn {
		return
	}
	if err := enableAutoStart(); err != nil {
		logWarn("自启动任务已存在，但按当前路径重写失败：%v", err)
		return
	}
	logDebug("自启动任务已确认指向当前程序")
}

func enableAutoStart() error {
	exe, err := os.Executable()
	if err != nil {
		return fmt.Errorf("定位自身可执行文件失败：%w", err)
	}
	script := fmt.Sprintf(`
$ErrorActionPreference = 'Stop'
$exe = $env:VRTX_TASK_EXE
$user = "$env:USERDOMAIN\$env:USERNAME"
$action = New-ScheduledTaskAction -Execute $exe
$trigger = New-ScheduledTaskTrigger -AtLogOn -User $user
$trigger.Delay = 'PT10S'
$principal = New-ScheduledTaskPrincipal -UserId $user -LogonType Interactive -RunLevel Highest
$settings = New-ScheduledTaskSettingsSet -AllowStartIfOnBatteries -DontStopIfGoingOnBatteries -ExecutionTimeLimit (New-TimeSpan -Seconds 0)
Register-ScheduledTask -TaskName '%s' -Action $action -Trigger $trigger -Principal $principal -Settings $settings -Force | Out-Null
`, apppaths.AutoStartTaskName)
	cmd := powershell(script)
	cmd.Env = append(os.Environ(), "VRTX_TASK_EXE="+exe)
	launch.HideWindow(cmd)
	if output, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("创建自启动任务失败：%w：%s", err, string(output))
	}
	return nil
}

func disableAutoStart() error {
	cmd := exec.Command("schtasks", "/delete", "/TN", taskName, "/F")
	launch.HideWindow(cmd)
	if output, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("删除自启动任务失败：%w：%s", err, string(output))
	}
	return nil
}
