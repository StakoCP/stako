// SPDX-License-Identifier: MIT
package jobs

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/StakoCP/stako/internal/agentclient"
	"github.com/StakoCP/stako/internal/store"
)

func TestRecoverInterruptedJobsOnStart(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()

	now := time.Now().UTC()
	if err := st.CreateJob(ctx, &store.Job{
		ID:        "j_stale_run",
		Type:      "docker.run",
		Status:    "running",
		CreatedBy: "admin",
		Payload:   []byte(`{"name":"app"}`),
		StartedAt: &now,
	}); err != nil {
		t.Fatalf("create running job: %v", err)
	}
	if err := st.CreateJob(ctx, &store.Job{
		ID:        "j_stale_queue",
		Type:      "docker.run",
		Status:    "queued",
		CreatedBy: "admin",
		Payload:   []byte(`{"name":"app2"}`),
	}); err != nil {
		t.Fatalf("create queued job: %v", err)
	}

	q := NewQueue(st, agentclient.New("", true))
	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	q.Start(runCtx)

	for _, id := range []string{"j_stale_run", "j_stale_queue"} {
		j, err := st.GetJob(ctx, id)
		if err != nil {
			t.Fatalf("get job %s: %v", id, err)
		}
		if j.Status != "failed" {
			t.Fatalf("job %s status = %q, want failed", id, j.Status)
		}
		if j.Error == nil || *j.Error == "" || j.FinishedAt == nil {
			t.Fatalf("job %s expected error and finished_at set, got err=%v finished=%v", id, j.Error, j.FinishedAt)
		}
	}

	_, _, running, err := st.Counts(ctx)
	if err != nil {
		t.Fatalf("counts: %v", err)
	}
	if running != 0 {
		t.Fatalf("running jobs = %d, want 0", running)
	}
}
