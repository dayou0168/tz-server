package mobilepush

import (
	"context"
	"errors"
	"testing"

	"go.uber.org/zap/zaptest"

	"telesrv/internal/domain"
)

type fakeDeviceStore struct {
	devices []domain.MobilePushDevice
	deleted []string
}

func (s *fakeDeviceStore) UpsertMobilePushDevice(context.Context, domain.MobilePushDevice) error {
	return nil
}
func (s *fakeDeviceStore) DeleteMobilePushDevice(context.Context, int64, int, string) error {
	return nil
}
func (s *fakeDeviceStore) DeleteMobilePushToken(_ context.Context, _ int, token string) error {
	s.deleted = append(s.deleted, token)
	return nil
}
func (s *fakeDeviceStore) ListMobilePushDevices(context.Context, int64) ([]domain.MobilePushDevice, error) {
	return s.devices, nil
}

type fakeSender struct {
	sent    []string
	invalid map[string]bool
}

func (s *fakeSender) SendSync(_ context.Context, token string, _ int64) (bool, error) {
	s.sent = append(s.sent, token)
	if s.invalid[token] {
		return true, errors.New("unregistered")
	}
	return false, nil
}

func TestDispatcherSendsOnlyFCMAndRemovesInvalidToken(t *testing.T) {
	devices := &fakeDeviceStore{devices: []domain.MobilePushDevice{
		{UserID: 42, TokenType: fcmTokenType, Token: "valid"},
		{UserID: 42, TokenType: fcmTokenType, Token: "expired"},
		{UserID: 42, TokenType: 1, Token: "apns"},
	}}
	sender := &fakeSender{invalid: map[string]bool{"expired": true}}
	d := &Dispatcher{store: devices, sender: sender, log: zaptest.NewLogger(t)}
	d.sendUser(context.Background(), 42)
	if len(sender.sent) != 2 || sender.sent[0] != "valid" || sender.sent[1] != "expired" {
		t.Fatalf("sent = %v, want valid and expired FCM tokens", sender.sent)
	}
	if len(devices.deleted) != 1 || devices.deleted[0] != "expired" {
		t.Fatalf("deleted = %v, want expired token", devices.deleted)
	}
}
