//go:build !windows

package app

func nativeGetWindowBounds() (x, y, w, h int, ok bool) {
	return 0, 0, 0, 0, false
}

func nativeRestoreNormalWindow(saved bool, savedX, savedY, savedW, savedH int) bool {
	return false
}

func nativeWindowMaximisedState() (known, maximised bool) {
	return false, false
}

func nativeWindowIsMaximised() bool {
	return false
}
