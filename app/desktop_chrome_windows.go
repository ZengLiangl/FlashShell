//go:build windows

package app

import (
	"sync"
	"sync/atomic"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	wmDestroy       = 0x0002
	wmMove          = 0x0003
	wmSize          = 0x0005
	wmTimer         = 0x0113
	wmRButtonUp     = 0x0205
	wmLButtonUp     = 0x0202
	wmLButtonDblClk = 0x0203
	wmDpiChanged    = 0x02E0
	wmTrayCallback  = 0x8000 + 32
	wmWebViewResync = 0x8000 + 33
	swpNoSize       = 0x0001
	swpNoMove       = 0x0002
	sizeRestored    = 0
	sizeMinimized   = 1
	sizeMaximized   = 2
	trayUID         = 1

	timerWebViewResyncID      = 0x5756
	timerWebViewResyncDelayMs = 150

	nimAdd     = 0
	nimModify  = 1
	nimDelete  = 2
	nifMessage = 0x01
	nifIcon    = 0x02
	nifTip     = 0x04

	wsExLayered    = 0x00080000
	lwaAlpha       = 0x00000002
	swHideCmd      = 0
	swShowCmd      = 5
	swRestoreCmd   = 9
	mfString       = 0x0000
	tpmRightButton = 0x0002
	tpmReturnCmd   = 0x0100

	idTrayShow = 1
	idTrayQuit = 2

	gwlpWndProc = ^uintptr(3)  // -4
	gwlExStyle  = ^uintptr(19) // -20
)

type notifyIconDataW struct {
	CbSize           uint32
	Hwnd             windows.HWND
	UID              uint32
	Flags            uint32
	CallbackMessage  uint32
	HIcon            windows.Handle
	Tip              [128]uint16
}

type point struct {
	X, Y int32
}

var (
	procSetWindowLongPtrW = user32.NewProc("SetWindowLongPtrW")
	procCallWindowProcW   = user32.NewProc("CallWindowProcW")
	procDefWindowProcW    = user32.NewProc("DefWindowProcW")
	procGetClientRect     = user32.NewProc("GetClientRect")
	procPostMessageW      = user32.NewProc("PostMessageW")
	procSetTimer          = user32.NewProc("SetTimer")
	procKillTimer         = user32.NewProc("KillTimer")
	procGetWindowLongW    = user32.NewProc("GetWindowLongW")
	procSetWindowLongW    = user32.NewProc("SetWindowLongW")
	procSetLayeredAttr    = user32.NewProc("SetLayeredWindowAttributes")
	procSetForeground     = user32.NewProc("SetForegroundWindow")
	procGetCursorPos      = user32.NewProc("GetCursorPos")
	procCreatePopupMenu   = user32.NewProc("CreatePopupMenu")
	procAppendMenuW       = user32.NewProc("AppendMenuW")
	procTrackPopupMenu    = user32.NewProc("TrackPopupMenu")
	procDestroyMenu       = user32.NewProc("DestroyMenu")
	procSetMenuDefault    = user32.NewProc("SetMenuDefaultItem")
	procShellNotifyIconW  = shell32.NewProc("Shell_NotifyIconW")

	desktopHookOnce    sync.Once
	desktopWndProcCB   uintptr
	desktopOldProc     uintptr
	desktopHookHWND    windows.HWND
	desktopChromeMu    sync.Mutex
	trayAdded          bool
	// desktopLayoutDPI 记录当前窗口矩形是按哪个 DPI 布局的，用于识别最小化期间的 DPI 往返切换
	desktopLayoutDPI atomic.Uint32
	// desktopWasMinimized 标记窗口刚经历过最小化，还原后需强制通知 WebView2 重新同步显示器 DPI 与边界
	desktopWasMinimized atomic.Bool
)

func nativeEnsureWindowHook() {
	hwnd := findMainWindowHWND()
	if hwnd == 0 {
		return
	}
	desktopHookOnce.Do(func() {
		desktopWndProcCB = syscall.NewCallback(desktopWndProc)
	})
	desktopChromeMu.Lock()
	defer desktopChromeMu.Unlock()
	if desktopHookHWND == hwnd && desktopOldProc != 0 {
		return
	}
	r, _, _ := procSetWindowLongPtrW.Call(uintptr(hwnd), gwlpWndProc, desktopWndProcCB)
	if r == 0 {
		return
	}
	desktopOldProc = r
	desktopHookHWND = hwnd
	desktopLayoutDPI.Store(uint32(nativeWindowDPI(uintptr(hwnd))))
}

func desktopWndProc(hwnd, msg, wparam, lparam uintptr) uintptr {
	switch msg {
	case wmDpiChanged:
		if desktopHandleDPIChanged(hwnd, wparam, lparam) {
			return 0
		}
	case wmSize:
		if wparam == sizeMinimized {
			desktopWasMinimized.Store(true)
			break
		}
		if (wparam == sizeRestored || wparam == sizeMaximized) && desktopWasMinimized.Swap(false) {
			r, _, _ := procCallWindowProcW.Call(desktopOldProc, hwnd, msg, wparam, lparam)
			desktopScheduleWebViewResync(hwnd)
			return r
		}
	case wmWebViewResync:
		desktopResyncWebView(hwnd, false)
		return 0
	case wmTimer:
		if wparam == timerWebViewResyncID {
			procKillTimer.Call(hwnd, timerWebViewResyncID)
			desktopResyncWebView(hwnd, true)
			return 0
		}
	case wmTrayCallback:
		switch lparam {
		case wmLButtonUp, wmLButtonDblClk:
			if desktopApp != nil {
				desktopApp.ShowMainWindow()
			}
		case wmRButtonUp:
			showTrayMenu(windows.HWND(hwnd))
		}
		return 0
	case wmDestroy:
		procKillTimer.Call(hwnd, timerWebViewResyncID)
		nativeRemoveTrayLocked()
	}
	r, _, _ := procCallWindowProcW.Call(desktopOldProc, hwnd, msg, wparam, lparam)
	return r
}

// desktopHandleDPIChanged 判断是否拦截 WM_DPICHANGED，不交给 Wails 按系统建议矩形 SetWindowPos。
// 副屏缩放与主屏不同时：最小化窗口被系统挪到 (-32000,-32000) 会被判到主屏 DPI，还原时再切回；
// 最大化窗口的尺寸由显示器工作区决定。这两种情况套用建议矩形都会把窗口缩放成错误分辨率。
// 拦截时仍需调用 DefWindowProcW 并重新同步 WebView2，否则子窗口（WebView2）会停留在旧 DPI。
func desktopHandleDPIChanged(hwnd, wparam, lparam uintptr) bool {
	newDPI := uint32(wparam & 0xFFFF)
	if newDPI == 0 {
		return false
	}
	if r, _, _ := procIsIconic.Call(hwnd); r != 0 {
		return true
	}
	var curRect win32Rect
	if r, _, _ := procGetWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&curRect))); r != 0 {
		if curRect.Left <= -30000 || curRect.Top <= -30000 {
			return true
		}
	}
	if r, _, _ := procIsZoomed.Call(hwnd); r != 0 {
		desktopLayoutDPI.Store(newDPI)
		procDefWindowProcW.Call(hwnd, wmDpiChanged, wparam, lparam)
		desktopScheduleWebViewResync(hwnd)
		return true
	}
	// 最小化期间被拦截的 DPI 往返：当前矩形本就按该 DPI 布局，跳过 Wails 二次缩放，但必须同步 WebView2
	if desktopLayoutDPI.Load() == newDPI {
		procDefWindowProcW.Call(hwnd, wmDpiChanged, wparam, lparam)
		desktopScheduleWebViewResync(hwnd)
		return true
	}
	desktopLayoutDPI.Store(newDPI)
	desktopScheduleWebViewResync(hwnd)
	return false
}

// desktopRefreshFrame 触发 WM_NCCALCSIZE，让无边框窗口按当前显示器重新计算客户区。
func desktopRefreshFrame(hwnd uintptr) {
	procSetWindowPos.Call(hwnd, 0, 0, 0, 0, 0, swpNoMove|swpNoSize|swpNoZOrder|swpNoActivate|swpFrameChanged)
}

func makeWinLParam(lo, hi int32) uintptr {
	return uintptr(uint32(uint16(lo)) | (uint32(uint16(hi)) << 16))
}

// desktopScheduleWebViewResync 安排本轮消息尾部 + 150ms 后两次 WebView2 同步，
// 覆盖 Windows 还原动画与 Chromium 跨进程更新 RasterizationScale 的时序差。
func desktopScheduleWebViewResync(hwnd uintptr) {
	if hwnd == 0 {
		return
	}
	procPostMessageW.Call(hwnd, wmWebViewResync, 0, 0)
	procSetTimer.Call(hwnd, timerWebViewResyncID, timerWebViewResyncDelayMs, 0)
}

// desktopResyncWebView 强制触发 Wails 的 NotifyParentWindowPositionChanged 与 chromium.Resize。
// 普通窗口在 nudge=true 时通过 1px 宽度往返绕过 WebView2 put_Bounds 对相同矩形的缓存跳过。
func desktopResyncWebView(hwnd uintptr, nudge bool) {
	if desktopOldProc == 0 || hwnd == 0 {
		return
	}
	if r, _, _ := procIsWindowVisible.Call(hwnd); r == 0 {
		return
	}
	if r, _, _ := procIsIconic.Call(hwnd); r != 0 {
		return
	}
	if dpi := nativeWindowDPI(hwnd); dpi > 0 {
		desktopLayoutDPI.Store(uint32(dpi))
	}
	desktopRefreshFrame(hwnd)

	var wr win32Rect
	if r, _, _ := procGetWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&wr))); r != 0 {
		procCallWindowProcW.Call(desktopOldProc, hwnd, wmMove, 0, makeWinLParam(wr.Left, wr.Top))
	}

	zoomed := false
	if r, _, _ := procIsZoomed.Call(hwnd); r != 0 {
		zoomed = true
	}

	if nudge && !zoomed && wr.Right-wr.Left > 200 && wr.Bottom-wr.Top > 200 {
		w := wr.Right - wr.Left
		h := wr.Bottom - wr.Top
		flags := uintptr(swpNoMove | swpNoZOrder | swpNoActivate)
		procSetWindowPos.Call(hwnd, 0, 0, 0, uintptr(w-1), uintptr(h), flags)
		procSetWindowPos.Call(hwnd, 0, 0, 0, uintptr(w), uintptr(h), flags)
		return
	}

	var cr win32Rect
	if r, _, _ := procGetClientRect.Call(hwnd, uintptr(unsafe.Pointer(&cr))); r != 0 {
		sizeType := uintptr(sizeRestored)
		if zoomed {
			sizeType = uintptr(sizeMaximized)
		}
		procCallWindowProcW.Call(desktopOldProc, hwnd, wmSize, sizeType, makeWinLParam(cr.Right-cr.Left, cr.Bottom-cr.Top))
	}
}

func nativeApplyWindowOpacity(opacity float64) {
	hwnd := findMainWindowHWND()
	if hwnd == 0 {
		return
	}
	ex, _, _ := procGetWindowLongW.Call(uintptr(hwnd), gwlExStyle)
	if ex&wsExLayered == 0 {
		procSetWindowLongW.Call(uintptr(hwnd), gwlExStyle, ex|wsExLayered)
	}
	alpha := byte(255)
	if opacity < 0.995 {
		alpha = byte(opacity*255 + 0.5)
		if alpha < 102 {
			alpha = 102 // 约 40%
		}
	}
	procSetLayeredAttr.Call(uintptr(hwnd), 0, uintptr(alpha), lwaAlpha)
}

func nativeHideMainWindow(a *App) {
	hwnd := findMainWindowHWND()
	if hwnd != 0 {
		procShowWindow.Call(uintptr(hwnd), swHideCmd)
	}
	wailsHide(a)
}

func nativeShowMainWindow(a *App) {
	wailsShow(a)
	hwnd := findMainWindowHWND()
	if hwnd == 0 {
		return
	}
	procShowWindow.Call(uintptr(hwnd), swRestoreCmd)
	procShowWindow.Call(uintptr(hwnd), swShowCmd)
	procSetForeground.Call(uintptr(hwnd))
	desktopScheduleWebViewResync(uintptr(hwnd))
}

func nativeMainWindowVisible() bool {
	hwnd := findMainWindowHWND()
	if hwnd == 0 {
		return false
	}
	r, _, _ := procIsWindowVisible.Call(uintptr(hwnd))
	return r != 0
}

func nativeSetTrayEnabled(on bool) {
	nativeEnsureWindowHook()
	desktopChromeMu.Lock()
	defer desktopChromeMu.Unlock()
	if on {
		nativeAddTrayLocked()
		return
	}
	nativeRemoveTrayLocked()
}

func nativeAddTrayLocked() {
	hwnd := findMainWindowHWND()
	if hwnd == 0 {
		return
	}
	icon := winIconSmall
	if icon == 0 {
		icon = winIconBig
	}
	var nid notifyIconDataW
	nid.CbSize = uint32(unsafe.Sizeof(nid))
	nid.Hwnd = hwnd
	nid.UID = trayUID
	nid.Flags = nifMessage | nifIcon | nifTip
	nid.CallbackMessage = wmTrayCallback
	nid.HIcon = icon
	copyUTF16(nid.Tip[:], "FlashShell")
	cmd := uintptr(nimAdd)
	if trayAdded {
		cmd = nimModify
	}
	r, _, _ := procShellNotifyIconW.Call(cmd, uintptr(unsafe.Pointer(&nid)))
	if r != 0 {
		trayAdded = true
	}
}

func nativeRemoveTrayLocked() {
	if !trayAdded {
		return
	}
	hwnd := findMainWindowHWND()
	if hwnd == 0 {
		hwnd = desktopHookHWND
	}
	var nid notifyIconDataW
	nid.CbSize = uint32(unsafe.Sizeof(nid))
	nid.Hwnd = hwnd
	nid.UID = trayUID
	procShellNotifyIconW.Call(nimDelete, uintptr(unsafe.Pointer(&nid)))
	trayAdded = false
}

func showTrayMenu(hwnd windows.HWND) {
	menu, _, _ := procCreatePopupMenu.Call()
	if menu == 0 {
		return
	}
	defer procDestroyMenu.Call(menu)
	appendMenu(menu, idTrayShow, "显示 FlashShell")
	appendMenu(menu, idTrayQuit, "退出")
	procSetMenuDefault.Call(menu, idTrayShow, 0)
	var pt point
	procGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
	procSetForeground.Call(uintptr(hwnd))
	cmd, _, _ := procTrackPopupMenu.Call(menu, tpmRightButton|tpmReturnCmd, uintptr(pt.X), uintptr(pt.Y), 0, uintptr(hwnd), 0)
	switch cmd {
	case idTrayShow:
		if desktopApp != nil {
			desktopApp.ShowMainWindow()
		}
	case idTrayQuit:
		desktopQuitFromTray()
	}
}

func appendMenu(menu uintptr, id uintptr, text string) {
	p, _ := windows.UTF16PtrFromString(text)
	procAppendMenuW.Call(menu, mfString, id, uintptr(unsafe.Pointer(p)))
}

func copyUTF16(dst []uint16, s string) {
	u, err := windows.UTF16FromString(s)
	if err != nil {
		return
	}
	n := len(u)
	if n > len(dst) {
		n = len(dst)
		u[n-1] = 0
	}
	copy(dst, u[:n])
}
