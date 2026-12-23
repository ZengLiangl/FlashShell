//go:build windows

package app

import "unsafe"

const (
	swRestore               = 9
	monitorDefaultToNearest = 2
	swpNoZOrder             = 0x0004
	swpNoActivate           = 0x0010
	swpFrameChanged         = 0x0020
)

type win32Rect struct {
	Left   int32
	Top    int32
	Right  int32
	Bottom int32
}

type win32MonitorInfo struct {
	CbSize    uint32
	RcMonitor win32Rect
	RcWork    win32Rect
	DwFlags   uint32
}

var (
	procShowWindow        = user32.NewProc("ShowWindow")
	procIsZoomed          = user32.NewProc("IsZoomed")
	procIsIconic          = user32.NewProc("IsIconic")
	procGetWindowRect     = user32.NewProc("GetWindowRect")
	procSetWindowPos      = user32.NewProc("SetWindowPos")
	procMonitorFromWindow = user32.NewProc("MonitorFromWindow")
	procGetMonitorInfoW   = user32.NewProc("GetMonitorInfoW")
)

func nativeMainHWND() uintptr {
	return uintptr(findMainWindowHWND())
}

func nativeGetWindowBounds() (x, y, w, h int, ok bool) {
	nativeSavedBoundsDPI = 0
	hwnd := nativeMainHWND()
	if hwnd == 0 {
		return 0, 0, 0, 0, false
	}
	if r, _, _ := procIsZoomed.Call(hwnd); r != 0 {
		return 0, 0, 0, 0, false
	}
	if r, _, _ := procIsIconic.Call(hwnd); r != 0 {
		return 0, 0, 0, 0, false
	}
	var rc win32Rect
	if r, _, _ := procGetWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&rc))); r == 0 {
		return 0, 0, 0, 0, false
	}
	w = int(rc.Right - rc.Left)
	h = int(rc.Bottom - rc.Top)
	if w < 200 || h < 200 {
		return 0, 0, 0, 0, false
	}
	nativeSavedBoundsDPI = nativeWindowDPI(hwnd)
	return int(rc.Left), int(rc.Top), w, h, true
}

// nativeSavedBoundsDPI 是最近一次 nativeGetWindowBounds 取到的窗口 DPI；保存的宽高是该 DPI 下的物理像素。
var nativeSavedBoundsDPI int

func nativeWindowMonitorWorkRect(hwnd uintptr) (windowRect, bool) {
	hMon, _, _ := procMonitorFromWindow.Call(hwnd, monitorDefaultToNearest)
	if hMon == 0 {
		return windowRect{}, false
	}
	var mi win32MonitorInfo
	mi.CbSize = uint32(unsafe.Sizeof(mi))
	if r, _, _ := procGetMonitorInfoW.Call(hMon, uintptr(unsafe.Pointer(&mi))); r == 0 {
		return windowRect{}, false
	}
	return windowRect{
		Left:   int(mi.RcWork.Left),
		Top:    int(mi.RcWork.Top),
		Right:  int(mi.RcWork.Right),
		Bottom: int(mi.RcWork.Bottom),
	}, true
}

func nativeWindowDPI(hwnd uintptr) int {
	if procGetDpiForWindow.Find() != nil {
		return 96
	}
	dpi, _, _ := procGetDpiForWindow.Call(hwnd)
	if dpi == 0 {
		return 96
	}
	return int(dpi)
}

// nativeRestoreNormalWindow 在 Windows 上直接用 Win32 API 还原最大化窗口并设置绝对虚拟屏坐标。
// Wails v2 的 WindowGetPosition 返回绝对坐标，而 WindowSetPosition 会再叠加当前显示器 workRect.Left/Top，
// 在扩展屏上会导致窗口被双倍偏移并直接移出屏幕。
func nativeRestoreNormalWindow(saved bool, savedX, savedY, savedW, savedH int) bool {
	hwnd := nativeMainHWND()
	if hwnd == 0 {
		return false
	}
	// 在 SW_RESTORE 之前先取当前所在显示器工作区，避免最大化窗口被拉回主屏或移出屏幕。
	work, hasWork := nativeWindowMonitorWorkRect(hwnd)
	dpi := nativeWindowDPI(hwnd)

	procShowWindow.Call(hwnd, swRestore)

	if !hasWork {
		work, hasWork = nativeWindowMonitorWorkRect(hwnd)
	}
	if dpi <= 0 {
		dpi = nativeWindowDPI(hwnd)
	}
	// 最大化期间换到了缩放比例不同的显示器：原尺寸是旧 DPI 下的物理像素，需按新 DPI 换算后再居中
	if saved && hasWork && nativeSavedBoundsDPI > 0 && dpi != nativeSavedBoundsDPI &&
		!(savedX < work.Right && savedX+savedW > work.Left && savedY < work.Bottom && savedY+savedH > work.Top) {
		savedW = (savedW*dpi + nativeSavedBoundsDPI/2) / nativeSavedBoundsDPI
		savedH = (savedH*dpi + nativeSavedBoundsDPI/2) / nativeSavedBoundsDPI
	}

	x, y, w, h := resolveNativeRestoreBounds(saved, savedX, savedY, savedW, savedH, work, hasWork, dpi)
	procSetWindowPos.Call(
		hwnd,
		0,
		uintptr(int32(x)),
		uintptr(int32(y)),
		uintptr(int32(w)),
		uintptr(int32(h)),
		swpNoZOrder|swpNoActivate|swpFrameChanged,
	)
	return true
}

// nativeWindowMaximisedState 返回 (已知 HWND, 是否最大化)。
// HWND 可用时以 IsZoomed 为准，避免拖动还原后仍被内部标记误判为最大化。
func nativeWindowMaximisedState() (known, maximised bool) {
	hwnd := nativeMainHWND()
	if hwnd == 0 {
		return false, false
	}
	r, _, _ := procIsZoomed.Call(hwnd)
	return true, r != 0
}

func nativeWindowIsMaximised() bool {
	_, max := nativeWindowMaximisedState()
	return max
}
