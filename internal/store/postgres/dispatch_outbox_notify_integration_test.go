package postgres

import (
	"context"
	"testing"
	"time"

	"telesrv/internal/domain"
)

// TestDispatchOutboxNotifyAfterCommitPostgres locks the latency accelerator to
// PostgreSQL transaction semantics: a listener never observes an uncommitted
// outbox row, then receives the target user promptly after commit. Durable
// polling and updates.getDifference remain the recovery paths if LISTEN drops.
func TestDispatchOutboxNotifyAfterCommitPostgres(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()
	suffix := randomSuffix(t)
	owner := createTestUser(t, ctx, NewUserStore(pool), "+1887"+suffix+"01", "OutboxNotify", "")
	t.Cleanup(func() {
		_, _ = pool.Exec(ctx, "DELETE FROM dispatch_outbox WHERE target_user_id = $1", owner.ID)
		_, _ = pool.Exec(ctx, "DELETE FROM users WHERE id = $1", owner.ID)
	})

	listenCtx, cancelListen := context.WithCancel(ctx)
	defer cancelListen()
	notifications := make(chan int64, 16)
	listenerDone := make(chan error, 1)
	go func() {
		listenerDone <- NewDispatchOutboxStore(pool).ListenPending(listenCtx, func(userID int64) {
			notifications <- userID
		})
	}()

	select {
	case userID := <-notifications:
		if userID != 0 {
			t.Fatalf("listener readiness payload = %d, want 0", userID)
		}
	case err := <-listenerDone:
		t.Fatalf("listener stopped before ready: %v", err)
	case <-time.After(2 * time.Second):
		t.Fatal("listener did not become ready")
	}

	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatalf("begin update transaction: %v", err)
	}
	committed := false
	defer func() {
		if !committed {
			_ = tx.Rollback(ctx)
		}
	}()
	if _, err := NewUpdateEventStore(tx).AppendAllocatedWithDispatch(ctx, owner.ID, domain.UpdateEvent{
		Type:     domain.UpdateEventDialogPinned,
		PtsCount: 1,
		Date:     1700002300,
		Peer:     domain.Peer{Type: domain.PeerTypeUser, ID: owner.ID},
		Bool:     true,
	}, [8]byte{}, 0); err != nil {
		t.Fatalf("append transactional update: %v", err)
	}

	select {
	case got := <-notifications:
		t.Fatalf("received notification for user %d before transaction commit", got)
	case <-time.After(100 * time.Millisecond):
	}

	commitStarted := time.Now()
	if err := tx.Commit(ctx); err != nil {
		t.Fatalf("commit update transaction: %v", err)
	}
	committed = true

	for {
		select {
		case got := <-notifications:
			if got != owner.ID {
				continue
			}
			latency := time.Since(commitStarted)
			if latency >= time.Second {
				t.Fatalf("commit-to-notify latency = %s, want <1s idle polling ceiling", latency)
			}
			t.Logf("commit-to-notify latency: %s", latency)
			cancelListen()
			select {
			case <-listenerDone:
			case <-time.After(2 * time.Second):
				t.Fatal("listener did not stop after cancellation")
			}
			return
		case err := <-listenerDone:
			t.Fatalf("listener stopped before commit notification: %v", err)
		case <-time.After(2 * time.Second):
			t.Fatal("commit notification did not arrive")
		}
	}
}
