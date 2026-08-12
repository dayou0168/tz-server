package mobilepush

import (
	"context"

	"go.uber.org/zap"

	"telesrv/internal/store"
)

const fcmTokenType = 2

type syncSender interface {
	SendSync(ctx context.Context, token string, userID int64) (invalid bool, err error)
}

type Dispatcher struct {
	store   store.MobilePushDeviceStore
	sender  syncSender
	log     *zap.Logger
	queue   chan int64
	workers int
}

func NewDispatcher(deviceStore store.MobilePushDeviceStore, projectID, credentialsFile string, workers, queueSize int, log *zap.Logger) (*Dispatcher, error) {
	sender, err := newFCMClient(projectID, credentialsFile)
	if err != nil {
		return nil, err
	}
	if workers <= 0 {
		workers = 2
	}
	if queueSize <= 0 {
		queueSize = 4096
	}
	if log == nil {
		log = zap.NewNop()
	}
	return &Dispatcher{store: deviceStore, sender: sender, log: log, queue: make(chan int64, queueSize), workers: workers}, nil
}

func (d *Dispatcher) NudgeUser(userID int64) {
	if d == nil || userID <= 0 {
		return
	}
	select {
	case d.queue <- userID:
	default:
		d.log.Warn("mobile push queue full", zap.Int64("user_id", userID))
	}
}

func (d *Dispatcher) Run(ctx context.Context) {
	if d == nil || d.store == nil || d.sender == nil {
		return
	}
	for worker := 0; worker < d.workers; worker++ {
		go d.runWorker(ctx)
	}
	<-ctx.Done()
}

func (d *Dispatcher) runWorker(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case userID := <-d.queue:
			d.sendUser(ctx, userID)
		}
	}
}

func (d *Dispatcher) sendUser(ctx context.Context, userID int64) {
	devices, err := d.store.ListMobilePushDevices(ctx, userID)
	if err != nil {
		d.log.Warn("list mobile push devices", zap.Int64("user_id", userID), zap.Error(err))
		return
	}
	for _, device := range devices {
		if device.TokenType != fcmTokenType {
			continue
		}
		invalid, err := d.sender.SendSync(ctx, device.Token, userID)
		if err == nil {
			continue
		}
		if invalid {
			if deleteErr := d.store.DeleteMobilePushToken(ctx, device.TokenType, device.Token); deleteErr != nil {
				d.log.Warn("remove invalid mobile push token", zap.Int64("user_id", userID), zap.Error(deleteErr))
			}
			continue
		}
		d.log.Warn("send mobile push sync", zap.Int64("user_id", userID), zap.Error(err))
	}
}
