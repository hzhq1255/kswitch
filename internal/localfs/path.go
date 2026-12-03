package localfs

import (
	"path/filepath"
	"strings"
)

// Absolute 保留现有本地路径规范化行为；不用于替代打开输入文件时的逐段解析。
func Absolute(home, path string) (string, error) {
	if strings.HasPrefix(path, "~/") {
		path = filepath.Join(home, path[2:])
	}
	return filepath.Abs(path)
}
