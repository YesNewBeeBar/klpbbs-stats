//go:build windows

package main

import (
	"fmt"
	"os"

	"golang.org/x/sys/windows/registry"
)

const autoStartValueName = "KLPBBSStats"

func setAutoStart(enabled bool) error {
	key, _, err := registry.CreateKey(registry.CURRENT_USER, `Software\Microsoft\Windows\CurrentVersion\Run`, registry.SET_VALUE|registry.QUERY_VALUE)
	if err != nil {
		return fmt.Errorf("打开开机自启注册表项失败：%w", err)
	}
	defer key.Close()
	if !enabled {
		err = key.DeleteValue(autoStartValueName)
		if err != nil && err != registry.ErrNotExist {
			return fmt.Errorf("移除开机自启项失败：%w", err)
		}
		return nil
	}
	exe, err := os.Executable()
	if err != nil {
		return fmt.Errorf("获取程序路径失败：%w", err)
	}
	if err := key.SetStringValue(autoStartValueName, `"`+exe+`"`); err != nil {
		return fmt.Errorf("写入开机自启项失败：%w", err)
	}
	return nil
}
