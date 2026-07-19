package postgres

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"telesrv/internal/authpassword"
	"telesrv/internal/domain"
)

func TestLoginPasswordMigrationAndStorePostgres(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()
	store := NewUserStore(pool)
	suffix := time.Now().UnixNano()
	phone := fmt.Sprintf("15558%08d", suffix%100000000)
	user, err := store.Create(ctx, domain.User{AccessHash: suffix, Phone: phone, FirstName: "PasswordMigration"})
	if err != nil {
		t.Fatalf("create fixture user: %v", err)
	}
	t.Cleanup(func() { _, _ = pool.Exec(context.Background(), `DELETE FROM users WHERE id=$1`, user.ID) })

	if _, found, err := store.LoginPasswordByUserID(ctx, user.ID); err != nil || found {
		t.Fatalf("legacy account password found=%v err=%v, want absent", found, err)
	}

	oldPassword := "test-only-old-password"
	oldHash, err := authpassword.Hash(oldPassword)
	if err != nil {
		t.Fatal(err)
	}
	first, found, err := store.SetLoginPassword(ctx, user.ID, oldHash, time.Now())
	if err != nil || !found || first.Version != 1 {
		t.Fatalf("initial password=%+v found=%v err=%v", first, found, err)
	}
	if first.Hash == oldPassword || !strings.HasPrefix(first.Hash, "$argon2id$") || !authpassword.Verify(first.Hash, oldPassword) {
		t.Fatal("initial password was not stored as a usable Argon2id hash")
	}

	newPassword := "test-only-new-password"
	newHash, err := authpassword.Hash(newPassword)
	if err != nil {
		t.Fatal(err)
	}
	second, found, err := store.SetLoginPassword(ctx, user.ID, newHash, time.Now().Add(time.Second))
	if err != nil || !found || second.Version != 2 {
		t.Fatalf("reset password=%+v found=%v err=%v", second, found, err)
	}
	if authpassword.Verify(second.Hash, oldPassword) || !authpassword.Verify(second.Hash, newPassword) {
		t.Fatal("password reset did not immediately replace the old verifier")
	}

	var nullable, versionDefaultOK, constraintValidated bool
	if err := pool.QueryRow(ctx, `
SELECT
  (SELECT is_nullable='YES' FROM information_schema.columns WHERE table_schema='public' AND table_name='users' AND column_name='login_password_hash'),
  (SELECT column_default='0' FROM information_schema.columns WHERE table_schema='public' AND table_name='users' AND column_name='login_password_version'),
  (SELECT convalidated FROM pg_constraint WHERE conrelid='users'::regclass AND conname='users_login_password_state_check')
`).Scan(&nullable, &versionDefaultOK, &constraintValidated); err != nil {
		t.Fatalf("inspect password migration: %v", err)
	}
	if !nullable || !versionDefaultOK || !constraintValidated {
		t.Fatalf("migration state nullable=%v version_default=%v constraint_valid=%v", nullable, versionDefaultOK, constraintValidated)
	}
}
