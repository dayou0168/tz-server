package admin

import (
	"errors"
	"testing"
	"time"
)

func TestPrivateRecordCursorBindsQuery(t *testing.T) {
	filter := PrivateRecordFilter{
		OwnerUserID: 1001,
		PeerUserID:  1002,
		From:        time.Unix(10, 0).UTC(),
		To:          time.Unix(20, 0).UTC(),
	}
	cursor, err := resolvePrivateRecordCursor(filter, "messages")
	if err != nil {
		t.Fatal(err)
	}
	cursor.SnapshotBoxID = 80
	cursor.BeforeDate = 18
	cursor.BeforeID = 70
	encoded, err := encodePrivateRecordCursor(cursor)
	if err != nil {
		t.Fatal(err)
	}
	filter.Cursor = encoded
	decoded, err := resolvePrivateRecordCursor(filter, "messages")
	if err != nil || decoded != cursor {
		t.Fatalf("decoded=%+v err=%v", decoded, err)
	}

	filter.PeerUserID++
	if _, err := resolvePrivateRecordCursor(filter, "messages"); !errors.Is(err, ErrInvalidCursor) {
		t.Fatalf("mismatched peer err=%v", err)
	}
	filter.PeerUserID--
	if _, err := resolvePrivateRecordCursor(filter, "conversations"); !errors.Is(err, ErrInvalidCursor) {
		t.Fatalf("mismatched kind err=%v", err)
	}
}

func TestPrivateRecordFilterNormalizesRangeAndLimit(t *testing.T) {
	filter, err := normalizePrivateRecordFilter(PrivateRecordFilter{Limit: 999}, 50, 200)
	if err != nil || filter.Limit != 200 {
		t.Fatalf("filter=%+v err=%v", filter, err)
	}
	_, err = normalizePrivateRecordFilter(PrivateRecordFilter{
		From: time.Unix(20, 0), To: time.Unix(10, 0),
	}, 50, 200)
	if err == nil {
		t.Fatal("reversed range was accepted")
	}
}
