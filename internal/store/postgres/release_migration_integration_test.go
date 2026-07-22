package postgres

import (
	"os"
	"testing"
)

func TestReleaseMigrationsReach0096(t *testing.T) {
	dsn := os.Getenv("TELESRV_RELEASE_TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("TELESRV_RELEASE_TEST_POSTGRES_DSN not set")
	}
	status, err := MigrateAndStatus(dsn)
	if err != nil {
		t.Fatalf("migrate release database: %v", err)
	}
	if status.Version != 96 || status.Dirty || status.Empty {
		t.Fatalf("migration status = %+v, want version=96 dirty=false empty=false", status)
	}
}
