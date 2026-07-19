package rpc

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/iamxvbaba/td/clock"
	"github.com/iamxvbaba/td/tg"
	"go.uber.org/zap/zaptest"

	appauth "telesrv/internal/app/auth"
	"telesrv/internal/authpassword"
	"telesrv/internal/domain"
	"telesrv/internal/store"
	"telesrv/internal/store/memory"
)

func TestLoginPasswordProtocolTwoAccountsAndNoFixedCodeFallback(t *testing.T) {
	ctx := context.Background()
	users := memory.NewUserStore()
	passwords := []string{"test-only-alpha-password", "test-only-beta-password"}
	phones := []string{"15559000001", "15559000002"}
	created := make([]domain.User, 2)
	for i := range phones {
		hash, err := authpassword.Hash(passwords[i])
		if err != nil {
			t.Fatal(err)
		}
		created[i], err = users.CreateWithLoginPassword(ctx, domain.User{
			AccessHash: int64(i + 11), Phone: phones[i], FirstName: "Protocol",
		}, hash, time.Now())
		if err != nil {
			t.Fatal(err)
		}
	}

	auths := memory.NewAuthorizationStore()
	codes := memory.NewCodeStore()
	service := appauth.NewService(users, auths, codes, nil, nil, "12345",
		appauth.WithPrecreatedAccountsOnly(true), appauth.WithLoginPasswords(users))
	router := New(Config{}, Deps{Auth: service}, zaptest.NewLogger(t), clock.System)

	for i := range phones {
		sent, err := router.onAuthSendCode(ctx, &tg.AuthSendCodeRequest{PhoneNumber: phones[i], APIID: 1})
		if err != nil {
			t.Fatalf("account %d auth.sendCode: %v", i, err)
		}
		challenge, ok := sent.(*tg.AuthSentCode)
		if !ok || challenge.PhoneCodeHash == "" {
			t.Fatalf("account %d sent code = %T, want challenge", i, sent)
		}
		if kind, ok := challenge.Type.(*tg.AuthSentCodeTypeApp); !ok || kind.Length != authpassword.MinLength {
			t.Fatalf("account %d sent-code type = %T, want app/min-password length", i, challenge.Type)
		}

		badCtx := WithAuthKeyID(ctx, [8]byte{byte(10 + i)})
		if _, err := router.onAuthSignIn(badCtx, &tg.AuthSignInRequest{
			PhoneNumber: phones[i], PhoneCodeHash: challenge.PhoneCodeHash, PhoneCode: "12345",
		}); err == nil || !strings.Contains(err.Error(), "PASSWORD_HASH_INVALID") {
			t.Fatalf("account %d fixed-code fallback err = %v, want generic password failure", i, err)
		}

		sent, err = router.onAuthSendCode(ctx, &tg.AuthSendCodeRequest{PhoneNumber: phones[i], APIID: 1})
		if err != nil {
			t.Fatalf("account %d second auth.sendCode: %v", i, err)
		}
		challenge = sent.(*tg.AuthSentCode)
		loginCtx := WithAuthKeyID(ctx, [8]byte{byte(20 + i)})
		got, err := router.onAuthSignIn(loginCtx, &tg.AuthSignInRequest{
			PhoneNumber: phones[i], PhoneCodeHash: challenge.PhoneCodeHash, PhoneCode: passwords[i],
		})
		if err != nil {
			t.Fatalf("account %d auth.signIn: %v", i, err)
		}
		authorized, ok := got.(*tg.AuthAuthorization)
		if !ok {
			t.Fatalf("account %d authorization = %T", i, got)
		}
		self, ok := authorized.User.(*tg.User)
		if !ok || self.ID != created[i].ID {
			t.Fatalf("account %d authorized user = %T/%+v, want %d", i, authorized.User, authorized.User, created[i].ID)
		}
	}

	legacyHash := "legacy-fixed-code-challenge"
	if err := codes.Set(ctx, legacyHash, store.PhoneCode{
		Version: store.PhoneCodeVersionCurrent, Phone: phones[0], IssuedUserID: created[0].ID,
		Code: "12345", Channel: store.PhoneCodeChannelPhone,
	}, time.Minute); err != nil {
		t.Fatal(err)
	}
	resent, err := router.onAuthResendCode(ctx, &tg.AuthResendCodeRequest{PhoneNumber: phones[0], PhoneCodeHash: legacyHash})
	if err != nil {
		t.Fatalf("resend legacy fixed-code challenge: %v", err)
	}
	upgraded := resent.(*tg.AuthSentCode)
	if _, err := router.onAuthSignIn(WithAuthKeyID(ctx, [8]byte{88}), &tg.AuthSignInRequest{
		PhoneNumber: phones[0], PhoneCodeHash: upgraded.PhoneCodeHash, PhoneCode: "12345",
	}); err == nil || !strings.Contains(err.Error(), "PASSWORD_HASH_INVALID") {
		t.Fatalf("resent legacy fixed code err = %v, want generic password failure", err)
	}
	if _, _, _, err := service.SignInWithEmail(ctx, domain.Authorization{}, phones[0], legacyHash, "12345"); err != appauth.ErrLoginPasswordInvalid {
		t.Fatalf("email verification fallback err = %v", err)
	}

	unknown, err := router.onAuthSendCode(ctx, &tg.AuthSendCodeRequest{PhoneNumber: "15559000999", APIID: 1})
	if err != nil {
		t.Fatalf("unknown account sendCode should be non-enumerating: %v", err)
	}
	challenge := unknown.(*tg.AuthSentCode)
	if _, err := router.onAuthSignIn(WithAuthKeyID(ctx, [8]byte{99}), &tg.AuthSignInRequest{
		PhoneNumber: "15559000999", PhoneCodeHash: challenge.PhoneCodeHash, PhoneCode: "test-only-unknown-password",
	}); err == nil || !strings.Contains(err.Error(), "PASSWORD_HASH_INVALID") {
		t.Fatalf("unknown account signIn err = %v, want generic password failure", err)
	}
}
