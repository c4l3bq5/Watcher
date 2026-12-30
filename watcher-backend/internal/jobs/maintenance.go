package jobs

import (
	"context"
	"log/slog"
	"time"

	"github.com/tercia/watcher-backend/internal/store"
)

func StartMaintenance(ctx context.Context, st *store.Store, log *slog.Logger, interval time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	run := func() {
		jobCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
		defer cancel()

		if n, err := st.ExpireStaleCommands(jobCtx); err != nil {
			log.Error("job_expire_commands_error", "error", err)
		} else if n > 0 {
			log.Info("job_expired_commands", "count", n)
		}

		if n, err := st.EndExpiredOverrides(jobCtx); err != nil {
			log.Error("job_end_overrides_error", "error", err)
		} else if n > 0 {
			log.Info("job_ended_overrides", "count", n)
		}

		if n, err := st.DeleteExpiredDiagnostics(jobCtx, 14*24*time.Hour); err != nil {
			log.Error("job_prune_diagnostics_error", "error", err)
		} else if n > 0 {
			log.Info("job_pruned_diagnostics", "count", n)
		}
	}

	run()
	for {
		select {
		case <-ctx.Done():
			log.Info("job_maintenance_stopped")
			return
		case <-ticker.C:
			run()
		}
	}
}