package postgres

import (
	"os"
	"testing"
)

func TestReleaseMigrationsReach0180(t *testing.T) {
	dsn := os.Getenv("TELESRV_RELEASE_TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("TELESRV_RELEASE_TEST_POSTGRES_DSN not set")
	}
	status, err := MigrateAndStatus(dsn)
	if err != nil {
		t.Fatalf("migrate release database: %v", err)
	}
	if status.Version != 180 || status.Dirty || status.Empty {
		t.Fatalf("migration status = %+v, want version=180 dirty=false empty=false", status)
	}
}
