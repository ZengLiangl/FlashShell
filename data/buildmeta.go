package data

import "strings"

// AppVersion 与 app.Version / wails.json info.productVersion 保持一致。
// 放在 data 包避免日志基础设施反向依赖 app 包；构建时也可注入：
//
//	-ldflags "-X FlashDock/data.AppVersion=1.1.61"
var AppVersion = "1.1.61"

// AppRunMode 用于区分生产包和 wails dev 产生的异常日志，构建/启动时可覆盖。
var AppRunMode = "production"

// AppBuildDescription 返回适合日志分隔头的版本与运行模式，防止 dev 中间态被误认为线上崩溃。
func AppBuildDescription() string {
	version := strings.TrimSpace(AppVersion)
	if version == "" {
		version = "unknown"
	}
	mode := strings.TrimSpace(AppRunMode)
	if mode == "" {
		mode = "production"
	}
	return "version=" + version + " mode=" + mode
}
