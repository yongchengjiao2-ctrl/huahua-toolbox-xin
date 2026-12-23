package speech

import (
	"embed"
	"sort"
)

// 识别程序、模型和拼音表的许可证原文，随程序一起分发，也写进离线包。
//
//go:embed licenses/*.txt
var licenseFiles embed.FS

func LicenseNames() []string {
	list, _ := licenseFiles.ReadDir("licenses")
	out := make([]string, 0, len(list))
	for _, f := range list {
		out = append(out, f.Name())
	}
	sort.Strings(out)
	return out
}

func License(name string) string {
	b, _ := licenseFiles.ReadFile("licenses/" + name)
	return string(b)
}
