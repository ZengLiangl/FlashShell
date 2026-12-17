//go:build !windows && !darwin && !dragonfly && !freebsd && !linux && !netbsd && !openbsd

package data

import "os"

// 其他平台没有可用的 advisory lock 实现；仍由进程内互斥保证单进程安全。
func lockNginxCertStateFile(*os.File) error   { return nil }
func unlockNginxCertStateFile(*os.File) error { return nil }
