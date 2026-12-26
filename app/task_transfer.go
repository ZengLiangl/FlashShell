package app

import (
	"time"

	"FlashDock/define"
)

// reportTaskTransfer 任务 upload 步骤进度上报到 Shell 传输队列
func (a *App) reportTaskTransfer(rec *define.SftpTransferRecord) {
	if rec == nil {
		return
	}
	if rec.ID == "" {
		return
	}
	now := time.Now().Unix()
	store := a.ensureTransferStore()
	store.mu.Lock()
	if prev, ok := store.items[rec.ID]; ok && prev != nil {
		if rec.StartedAt == 0 {
			rec.StartedAt = prev.StartedAt
		}
		if rec.Status == "done" && rec.SpeedBPS <= 0 {
			rec.SpeedBPS = prev.SpeedBPS
		}
	}
	if rec.StartedAt == 0 {
		rec.StartedAt = now
	}
	rec.UpdatedAt = now
	if rec.Status == "done" || rec.Status == "error" {
		rec.FinishedAt = now
		store.items[rec.ID] = rec
		cp := *rec
		store.mu.Unlock()
		a.emitTransfer(&cp)
		return
	}
	// running：异步推送，避免 Wails IPC 阻塞 SFTP 热路径
	store.items[rec.ID] = rec
	cp := *rec
	store.mu.Unlock()
	go a.emitTransfer(&cp)
}
