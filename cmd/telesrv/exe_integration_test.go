package main

import (
	"bytes"
	"context"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"go.uber.org/zap"

	"github.com/gotd/log/logzap"
	tdcrypto "github.com/iamxvbaba/td/crypto"
	"github.com/iamxvbaba/td/exchange"
	"github.com/iamxvbaba/td/mtproxy"
	"github.com/iamxvbaba/td/mtproxy/obfuscator"
	"github.com/iamxvbaba/td/proto/codec"
	"github.com/iamxvbaba/td/session"
	"github.com/iamxvbaba/td/telegram"
	"github.com/iamxvbaba/td/telegram/dcs"
	"github.com/iamxvbaba/td/tg"
	"github.com/iamxvbaba/td/transport"

	"telesrv/internal/mtprotoedge"
)

func TestExecutablePrivateMessageRoundTrip(t *testing.T) {
	exe := os.Getenv("TELESRV_TEST_EXE")
	if exe == "" {
		t.Skip("set TELESRV_TEST_EXE to run executable-level MTProto roundtrip")
	}
	repoRoot := filepath.Clean(filepath.Join("..", ".."))
	if !filepath.IsAbs(exe) {
		exe = filepath.Join(repoRoot, exe)
	}
	exeAbs, err := filepath.Abs(exe)
	if err != nil {
		t.Fatalf("resolve executable path: %v", err)
	}

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("reserve listen port: %v", err)
	}
	addr := ln.Addr().String()
	_ = ln.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()

	var stdout, stderr bytes.Buffer
	cmd := exec.CommandContext(ctx, exeAbs)
	cmd.Dir = repoRoot
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	cmd.Env = append(os.Environ(),
		"TELESRV_LISTEN="+addr,
		"TELESRV_ADVERTISE_IP=127.0.0.1",
	)
	if err := cmd.Start(); err != nil {
		t.Fatalf("start executable: %v", err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	processDone := false
	t.Cleanup(func() {
		if processDone {
			return
		}
		select {
		case <-done:
		default:
			_ = cmd.Process.Kill()
			<-done
		}
	})
	startupDeadline := time.NewTimer(30 * time.Second)
	startupPoll := time.NewTicker(100 * time.Millisecond)
	defer startupDeadline.Stop()
	defer startupPoll.Stop()
	ready := false
	for !ready {
		select {
		case err := <-done:
			processDone = true
			t.Fatalf("executable exited before client test: %v\nstdout:\n%s\nstderr:\n%s", err, stdout.String(), stderr.String())
		case <-startupPoll.C:
			conn, dialErr := net.DialTimeout("tcp", addr, 100*time.Millisecond)
			if dialErr == nil {
				_ = conn.Close()
				ready = true
			}
		case <-startupDeadline.C:
			t.Fatalf("wait executable listen timeout\nstdout:\n%s\nstderr:\n%s", stdout.String(), stderr.String())
		case <-ctx.Done():
			t.Fatalf("wait executable startup: %v\nstdout:\n%s\nstderr:\n%s", ctx.Err(), stdout.String(), stderr.String())
		}
	}

	rsaKeyPath := os.Getenv("TELESRV_RSA_KEY")
	if rsaKeyPath == "" {
		rsaKeyPath = filepath.Join(repoRoot, "data", "server_rsa.pem")
	}
	rsaKey, err := mtprotoedge.LoadOrGenerateRSAKey(rsaKeyPath)
	if err != nil {
		t.Fatalf("load rsa key: %v", err)
	}
	host, portStr, err := net.SplitHostPort(addr)
	if err != nil {
		t.Fatalf("split addr: %v", err)
	}
	var port int
	if _, err := fmt.Sscanf(portStr, "%d", &port); err != nil {
		t.Fatalf("parse port %q: %v", portStr, err)
	}

	newClientWithHandler := func(storage *session.StorageMemory, handler telegram.UpdateHandler) *telegram.Client {
		if handler == nil {
			handler = telegram.UpdateHandlerFunc(func(context.Context, tg.UpdatesClass) error { return nil })
		}
		opts := telegram.Options{
			PublicKeys:     []exchange.PublicKey{{RSA: &rsaKey.PublicKey}},
			Resolver:       noSecretObfuscatedResolver{addr: addr, dc: 2},
			DCList:         dcs.List{Options: []tg.DCOption{{ID: 2, IPAddress: host, Port: port, Static: true}}},
			Logger:         logzap.New(zap.NewNop()),
			SessionStorage: storage,
			UpdateHandler:  handler,
		}
		return telegram.NewClient(1, "hash", opts)
	}
	newClient := func(storage *session.StorageMemory) *telegram.Client {
		return newClientWithHandler(storage, nil)
	}
	messagesOf := func(history tg.MessagesMessagesClass) []tg.MessageClass {
		t.Helper()
		switch v := history.(type) {
		case *tg.MessagesMessages:
			return v.Messages
		case *tg.MessagesMessagesSlice:
			return v.Messages
		default:
			t.Fatalf("history = %T %+v, want messages", history, history)
			return nil
		}
	}
	signUp := func(storage *session.StorageMemory, phone, firstName string) tg.User {
		t.Helper()
		client := newClient(storage)
		var out tg.User
		if err := client.Run(ctx, func(ctx context.Context) error {
			raw := tg.NewClient(client)
			sent, err := raw.AuthSendCode(ctx, &tg.AuthSendCodeRequest{
				PhoneNumber: phone,
				APIID:       1,
				APIHash:     "hash",
				Settings:    tg.CodeSettings{},
			})
			if err != nil {
				return err
			}
			hash := sent.(*tg.AuthSentCode).PhoneCodeHash
			signInRes, err := raw.AuthSignIn(ctx, &tg.AuthSignInRequest{
				PhoneNumber:   phone,
				PhoneCodeHash: hash,
				PhoneCode:     "12345",
			})
			if err != nil {
				return err
			}
			if authz, ok := signInRes.(*tg.AuthAuthorization); ok {
				out = *(authz.User.(*tg.User))
				return nil
			}
			res, err := raw.AuthSignUp(ctx, &tg.AuthSignUpRequest{
				PhoneNumber:   phone,
				PhoneCodeHash: hash,
				FirstName:     firstName,
			})
			if err != nil {
				return err
			}
			authz := res.(*tg.AuthAuthorization)
			out = *(authz.User.(*tg.User))
			return nil
		}); err != nil {
			t.Fatalf("sign up %s: %v\nstdout:\n%s\nstderr:\n%s", firstName, err, stdout.String(), stderr.String())
		}
		return out
	}
	sendAndAssertHistory := func(storage *session.StorageMemory, to tg.User, body string, randomID int64, wantOut bool) {
		t.Helper()
		client := newClient(storage)
		if err := client.Run(ctx, func(ctx context.Context) error {
			raw := tg.NewClient(client)
			if _, err := raw.MessagesSendMessage(ctx, &tg.MessagesSendMessageRequest{
				Peer:     &tg.InputPeerUser{UserID: to.ID, AccessHash: to.AccessHash},
				Message:  body,
				RandomID: randomID,
			}); err != nil {
				return err
			}
			history, err := raw.MessagesGetHistory(ctx, &tg.MessagesGetHistoryRequest{
				Peer:  &tg.InputPeerUser{UserID: to.ID, AccessHash: to.AccessHash},
				Limit: 10,
			})
			if err != nil {
				return err
			}
			msgs := messagesOf(history)
			if len(msgs) == 0 {
				t.Fatalf("history = %T %+v, want messages", history, history)
			}
			msg, ok := msgs[0].(*tg.Message)
			if !ok || msg.Message != body || msg.Out != wantOut {
				t.Fatalf("latest message = %#v, want out=%v text=%q", msgs[0], wantOut, body)
			}
			return nil
		}); err != nil {
			t.Fatalf("send %q: %v\nstdout:\n%s\nstderr:\n%s", body, err, stdout.String(), stderr.String())
		}
	}
	readLatest := func(storage *session.StorageMemory, from tg.User, body string, wantOut bool) {
		t.Helper()
		client := newClient(storage)
		if err := client.Run(ctx, func(ctx context.Context) error {
			raw := tg.NewClient(client)
			history, err := raw.MessagesGetHistory(ctx, &tg.MessagesGetHistoryRequest{
				Peer:  &tg.InputPeerUser{UserID: from.ID, AccessHash: from.AccessHash},
				Limit: 10,
			})
			if err != nil {
				return err
			}
			msgs := messagesOf(history)
			if len(msgs) == 0 {
				t.Fatalf("history = %T %+v, want messages", history, history)
			}
			msg, ok := msgs[0].(*tg.Message)
			if !ok || msg.Message != body || msg.Out != wantOut {
				t.Fatalf("latest message = %#v, want out=%v text=%q", msgs[0], wantOut, body)
			}
			return nil
		}); err != nil {
			t.Fatalf("read latest %q: %v\nstdout:\n%s\nstderr:\n%s", body, err, stdout.String(), stderr.String())
		}
	}
	probeConfig := func() {
		t.Helper()
		client := newClient(&session.StorageMemory{})
		if err := client.Run(ctx, func(ctx context.Context) error {
			config, err := tg.NewClient(client).HelpGetConfig(ctx)
			if err != nil {
				return err
			}
			if config.ThisDC != 2 || len(config.DCOptions) != 1 {
				t.Fatalf("help.getConfig this_dc=%d dc_options=%d, want DC2 and one endpoint", config.ThisDC, len(config.DCOptions))
			}
			option := config.DCOptions[0]
			if option.ID != 2 || option.IPAddress != host || option.Port != port || !option.Static || !option.ThisPortOnly {
				t.Fatalf("help.getConfig endpoint = dc%d %s:%d static=%v this_port_only=%v, want DC2 %s:%d with stable flags", option.ID, option.IPAddress, option.Port, option.Static, option.ThisPortOnly, host, port)
			}
			t.Logf("help.getConfig protocol probe dc=%d endpoint_count=%d static=%v this_port_only=%v", option.ID, len(config.DCOptions), option.Static, option.ThisPortOnly)
			return nil
		}); err != nil {
			t.Fatalf("real MTProto help.getConfig probe: %v\nstdout:\n%s\nstderr:\n%s", err, stdout.String(), stderr.String())
		}
	}

	probeConfig()
	suffix := time.Now().UnixNano() % 100000000
	storageA := &session.StorageMemory{}
	storageB := &session.StorageMemory{}
	userA := signUp(storageA, fmt.Sprintf("+1555%08d", suffix), "ExeAlice")
	userB := signUp(storageB, fmt.Sprintf("+1556%08d", suffix), "ExeBob")

	sendAndAssertHistory(storageA, userB, "exe hello bob", time.Now().UnixNano(), true)
	readLatest(storageB, userA, "exe hello bob", false)
	sendAndAssertHistory(storageB, userA, "exe hi alice", time.Now().UnixNano()+1, true)
	readLatest(storageA, userB, "exe hi alice", false)

	// Keep both authenticated sessions online and prove that the committed outbox
	// wakes the receiver without waiting for periodic updates.getDifference. The
	// probe records only constructor/order/pts/timestamps; it never logs message text.
	type timedUpdate struct {
		kind      string
		pts       int
		messageID int
		maxID     int
		at        time.Time
	}
	updatesA := make(chan timedUpdate, 32)
	updatesB := make(chan timedUpdate, 32)
	var traceMu sync.Mutex
	traces := map[string][]string{"A": {}, "B": {}}
	recordUpdates := func(account string, dst chan<- timedUpdate, container tg.UpdatesClass) error {
		var list []tg.UpdateClass
		switch value := container.(type) {
		case *tg.Updates:
			list = value.Updates
		case *tg.UpdatesCombined:
			list = value.Updates
		case *tg.UpdateShort:
			list = []tg.UpdateClass{value.Update}
		}
		for _, class := range list {
			event := timedUpdate{kind: fmt.Sprintf("%T", class), at: time.Now()}
			switch update := class.(type) {
			case *tg.UpdateNewMessage:
				event.kind, event.pts = "new_message", update.Pts
				if message, ok := update.Message.(*tg.Message); ok {
					event.messageID = message.ID
				}
			case *tg.UpdateReadHistoryInbox:
				event.kind, event.pts, event.maxID = "read_inbox", update.Pts, update.MaxID
			case *tg.UpdateReadHistoryOutbox:
				event.kind, event.pts, event.maxID = "read_outbox", update.Pts, update.MaxID
			}
			traceMu.Lock()
			traces[account] = append(traces[account], fmt.Sprintf("%s pts=%d id=%d max_id=%d", event.kind, event.pts, event.messageID, event.maxID))
			traceMu.Unlock()
			select {
			case dst <- event:
			default:
			}
		}
		return nil
	}

	type onlineClient struct {
		raw    *tg.Client
		cancel context.CancelFunc
		done   chan error
	}
	startOnline := func(account string, storage *session.StorageMemory, updates chan<- timedUpdate) onlineClient {
		t.Helper()
		onlineCtx, onlineCancel := context.WithCancel(ctx)
		client := newClientWithHandler(storage, telegram.UpdateHandlerFunc(func(_ context.Context, container tg.UpdatesClass) error {
			return recordUpdates(account, updates, container)
		}))
		ready := make(chan *tg.Client, 1)
		done := make(chan error, 1)
		go func() {
			done <- client.Run(onlineCtx, func(runCtx context.Context) error {
				ready <- tg.NewClient(client)
				<-runCtx.Done()
				return nil
			})
		}()
		select {
		case raw := <-ready:
			return onlineClient{raw: raw, cancel: onlineCancel, done: done}
		case err := <-done:
			onlineCancel()
			t.Fatalf("online client stopped before ready: %v", err)
		case <-time.After(8 * time.Second):
			onlineCancel()
			t.Fatal("online client readiness timeout")
		}
		return onlineClient{}
	}
	stopOnline := func(client onlineClient) {
		t.Helper()
		client.cancel()
		select {
		case <-client.done:
		case <-time.After(5 * time.Second):
			t.Fatal("online client did not stop")
		}
	}
	waitUpdate := func(account string, ch <-chan timedUpdate, kind string, afterPts, afterMessageID int, timeout time.Duration) timedUpdate {
		t.Helper()
		timer := time.NewTimer(timeout)
		defer timer.Stop()
		for {
			select {
			case event := <-ch:
				if event.kind == kind && event.pts > afterPts && (kind != "new_message" || event.messageID > afterMessageID) {
					return event
				}
			case <-timer.C:
				traceMu.Lock()
				trace := append([]string(nil), traces[account]...)
				traceMu.Unlock()
				t.Fatalf("timed out waiting for %s after pts %d message_id %d; %s update trace=%v", kind, afterPts, afterMessageID, account, trace)
			}
		}
	}
	extractSentMessage := func(updates tg.UpdatesClass) (int, int) {
		t.Helper()
		full, ok := updates.(*tg.Updates)
		if !ok {
			t.Fatalf("send result = %T, want *tg.Updates", updates)
		}
		for _, class := range full.Updates {
			if update, ok := class.(*tg.UpdateNewMessage); ok {
				if message, ok := update.Message.(*tg.Message); ok {
					return message.ID, update.Pts
				}
			}
		}
		t.Fatal("send result has no updateNewMessage")
		return 0, 0
	}

	onlineA := startOnline("A", storageA, updatesA)
	onlineB := startOnline("B", storageB, updatesB)
	defer func() {
		if onlineA.cancel != nil {
			stopOnline(onlineA)
		}
		if onlineB.cancel != nil {
			stopOnline(onlineB)
		}
	}()
	stateA, err := onlineA.raw.UpdatesGetState(ctx)
	if err != nil {
		t.Fatalf("sender state before realtime send: %v", err)
	}
	stateB, err := onlineB.raw.UpdatesGetState(ctx)
	if err != nil {
		t.Fatalf("receiver state before realtime send: %v", err)
	}
	receiverHistory, err := onlineB.raw.MessagesGetHistory(ctx, &tg.MessagesGetHistoryRequest{
		Peer:  &tg.InputPeerUser{UserID: userA.ID, AccessHash: userA.AccessHash},
		Limit: 1,
	})
	if err != nil {
		t.Fatalf("receiver history before realtime send: %v", err)
	}
	receiverTopBefore := 0
	for _, class := range messagesOf(receiverHistory) {
		if message, ok := class.(*tg.Message); ok && message.ID > receiverTopBefore {
			receiverTopBefore = message.ID
		}
	}
	sendStarted := time.Now()
	sentResult, err := onlineA.raw.MessagesSendMessage(ctx, &tg.MessagesSendMessageRequest{
		Peer:     &tg.InputPeerUser{UserID: userB.ID, AccessHash: userB.AccessHash},
		Message:  "realtime probe",
		RandomID: time.Now().UnixNano() + 2,
	})
	if err != nil {
		t.Fatalf("realtime send: %v", err)
	}
	sendReturned := time.Now()
	senderMessageID, senderPts := extractSentMessage(sentResult)
	received := waitUpdate("B", updatesB, "new_message", stateB.Pts, receiverTopBefore, 2*time.Second)
	if received.messageID == 0 {
		t.Fatal("realtime updateNewMessage has no message id")
	}
	fanoutLatency := received.at.Sub(sendStarted)
	if fanoutLatency < 0 || fanoutLatency >= time.Second {
		t.Fatalf("online send-to-update latency = %s, want <1s polling ceiling", fanoutLatency)
	}

	readStarted := time.Now()
	if _, err := onlineB.raw.MessagesReadHistory(ctx, &tg.MessagesReadHistoryRequest{
		Peer:  &tg.InputPeerUser{UserID: userA.ID, AccessHash: userA.AccessHash},
		MaxID: received.messageID,
	}); err != nil {
		t.Fatalf("realtime readHistory: %v", err)
	}
	receiverRead := waitUpdate("B", updatesB, "read_inbox", received.pts, 0, 2*time.Second)
	senderRead := waitUpdate("A", updatesA, "read_outbox", senderPts, 0, 2*time.Second)
	if receiverRead.maxID < received.messageID || senderRead.maxID < senderMessageID {
		t.Fatalf("read watermarks receiver=%d sender=%d, want message ids receiver=%d sender=%d", receiverRead.maxID, senderRead.maxID, received.messageID, senderMessageID)
	}
	if receiverRead.at.Before(received.at) || senderRead.at.Before(received.at) {
		t.Fatalf("update order violated: new=%s inbox=%s outbox=%s", received.at.Format(time.RFC3339Nano), receiverRead.at.Format(time.RFC3339Nano), senderRead.at.Format(time.RFC3339Nano))
	}
	t.Logf("realtime timestamps sender_base_pts=%d send_start=%s send_result=%s recipient_new=%s recipient_read=%s sender_read=%s send_to_new=%s read_to_sender_ack=%s",
		stateA.Pts,
		sendStarted.Format(time.RFC3339Nano), sendReturned.Format(time.RFC3339Nano), received.at.Format(time.RFC3339Nano),
		receiverRead.at.Format(time.RFC3339Nano), senderRead.at.Format(time.RFC3339Nano), fanoutLatency, senderRead.at.Sub(readStarted))

	// Stop B, send another message, and recover it explicitly through the durable
	// difference stream. No online callback is required for correctness.
	differenceBase, err := onlineB.raw.UpdatesGetState(ctx)
	if err != nil {
		t.Fatalf("receiver state before disconnect: %v", err)
	}
	stopOnline(onlineB)
	onlineB = onlineClient{}
	for len(updatesB) > 0 {
		<-updatesB
	}
	offlineResult, err := onlineA.raw.MessagesSendMessage(ctx, &tg.MessagesSendMessageRequest{
		Peer:     &tg.InputPeerUser{UserID: userB.ID, AccessHash: userB.AccessHash},
		Message:  "difference probe",
		RandomID: time.Now().UnixNano() + 3,
	})
	if err != nil {
		t.Fatalf("offline send: %v", err)
	}
	_, _ = extractSentMessage(offlineResult)
	select {
	case event := <-updatesB:
		t.Fatalf("disconnected receiver got unexpected online update kind=%s pts=%d", event.kind, event.pts)
	case <-time.After(150 * time.Millisecond):
	}
	onlineB = startOnline("B", storageB, updatesB)
	difference, err := onlineB.raw.UpdatesGetDifference(ctx, &tg.UpdatesGetDifferenceRequest{
		Pts: differenceBase.Pts, Date: differenceBase.Date, Qts: differenceBase.Qts,
	})
	if err != nil {
		t.Fatalf("updates.getDifference after reconnect: %v", err)
	}
	fullDifference, ok := difference.(*tg.UpdatesDifference)
	if !ok {
		t.Fatalf("difference after reconnect = %T, want *tg.UpdatesDifference", difference)
	}
	foundOfflineMessage := false
	for _, class := range fullDifference.NewMessages {
		message, ok := class.(*tg.Message)
		if ok && !message.Out {
			foundOfflineMessage = true
			break
		}
	}
	if !foundOfflineMessage {
		t.Fatalf("difference missing disconnected recipient message; new_messages=%d", len(fullDifference.NewMessages))
	}
	t.Logf("difference recovery base_pts=%d final_pts=%d recovered_new_messages=%d", differenceBase.Pts, fullDifference.State.Pts, len(fullDifference.NewMessages))
}

type noSecretObfuscatedResolver struct {
	addr string
	dc   int
}

func (r noSecretObfuscatedResolver) Primary(ctx context.Context, _ int, _ dcs.List) (transport.Conn, error) {
	return r.connect(ctx)
}

func (r noSecretObfuscatedResolver) MediaOnly(ctx context.Context, _ int, _ dcs.List) (transport.Conn, error) {
	return r.connect(ctx)
}

func (r noSecretObfuscatedResolver) CDN(ctx context.Context, _ int, _ dcs.List) (transport.Conn, error) {
	return r.connect(ctx)
}

func (r noSecretObfuscatedResolver) connect(ctx context.Context) (_ transport.Conn, rerr error) {
	var dialer net.Dialer
	conn, err := dialer.DialContext(ctx, "tcp", r.addr)
	if err != nil {
		return nil, err
	}
	defer func() {
		if rerr != nil {
			_ = conn.Close()
		}
	}()

	obfsConn := obfuscator.Obfuscated2(tdcrypto.DefaultRand(), conn)
	if err := obfsConn.Handshake(codec.IntermediateClientStart, r.dc, mtproxy.Secret{}); err != nil {
		return nil, err
	}
	proto := transport.NewProtocol(func() transport.Codec {
		return codec.NoHeader{Codec: codec.Intermediate{}}
	})
	return proto.Handshake(obfsConn)
}
