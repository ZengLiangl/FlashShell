package app

import "FlashDock/data"

// ReportFrontendError 记录前端未捕获的异常（Vue errorHandler / window.onerror / unhandledrejection）到闪退日志。
func (a *App) ReportFrontendError(source, message, stack string) {
	data.LogCrash(source, message, stack)
}
