package app

import (
	"testing"

	"FlashDock/define"
)

func TestReportTaskTransferPreservesStartedAtAndSpeed(t *testing.T) {
	a := &App{}
	a.reportTaskTransfer(&define.SftpTransferRecord{
		ID:        "task-1",
		Direction: "upload",
		Name:      "demo.jar",
		Status:    "running",
		Total:     1024 * 1024,
		StartedAt: 1700000000,
	})
	a.reportTaskTransfer(&define.SftpTransferRecord{
		ID:          "task-1",
		Direction:   "upload",
		Name:        "demo.jar",
		Status:      "running",
		Total:       1024 * 1024,
		Transferred: 512 * 1024,
		Percent:     50,
		SpeedBPS:    256 * 1024,
	})
	rec := a.ensureTransferStore().items["task-1"]
	if rec == nil {
		t.Fatal("expected transfer record to be stored")
	}
	if rec.StartedAt != 1700000000 {
		t.Fatalf("StartedAt = %d, want 1700000000", rec.StartedAt)
	}
	if rec.SpeedBPS != 256*1024 {
		t.Fatalf("SpeedBPS = %v, want %v", rec.SpeedBPS, float64(256*1024))
	}

	a.reportTaskTransfer(&define.SftpTransferRecord{
		ID:          "task-1",
		Direction:   "upload",
		Name:        "demo.jar",
		Status:      "done",
		Total:       1024 * 1024,
		Transferred: 1024 * 1024,
		Percent:     100,
	})
	rec = a.ensureTransferStore().items["task-1"]
	if rec.StartedAt != 1700000000 {
		t.Fatalf("done StartedAt = %d, want 1700000000", rec.StartedAt)
	}
	if rec.SpeedBPS != 256*1024 {
		t.Fatalf("done SpeedBPS = %v, want preserved %v", rec.SpeedBPS, float64(256*1024))
	}
}
