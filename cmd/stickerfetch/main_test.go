package main

import (
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/iamxvbaba/td/tg"
)

func TestAPICredentialsEnvironmentOverride(t *testing.T) {
	t.Setenv("API_ID", "12345")
	t.Setenv("API_HASH", "temporary-hash")
	id, hash, err := apiCredentials()
	if err != nil || id != 12345 || hash != "temporary-hash" {
		t.Fatalf("apiCredentials() = (%d, %q, %v)", id, hash, err)
	}
}

func TestAPICredentialsRejectsPartialOverride(t *testing.T) {
	t.Setenv("API_ID", "")
	t.Setenv("API_HASH", "temporary-hash")
	if _, _, err := apiCredentials(); err == nil {
		t.Fatal("partial API credential override accepted")
	}
}

func TestSpecToInputSystemSets(t *testing.T) {
	tests := []struct {
		spec  string
		label string
		want  any
	}{
		{"emoji_default_statuses", "EmojiDefaultStatuses", &tg.InputStickerSetEmojiDefaultStatuses{}},
		{"emoji_channel_default_statuses", "EmojiChannelDefaultStatuses", &tg.InputStickerSetEmojiChannelDefaultStatuses{}},
		{"emoji_default_topic_icons", "EmojiDefaultTopicIcons", &tg.InputStickerSetEmojiDefaultTopicIcons{}},
		{"premium_gifts", "PremiumGifts", &tg.InputStickerSetPremiumGifts{}},
		{"ton_gifts", "TonGifts", &tg.InputStickerSetTonGifts{}},
	}
	for _, tt := range tests {
		t.Run(tt.spec, func(t *testing.T) {
			input, label, err := specToInput(tt.spec)
			if err != nil {
				t.Fatalf("specToInput: %v", err)
			}
			if label != tt.label {
				t.Fatalf("label = %q, want %q", label, tt.label)
			}
			if got, want := fmt.Sprintf("%T", input), fmt.Sprintf("%T", tt.want); got != want {
				t.Fatalf("input = %s, want %s", got, want)
			}
		})
	}
}

func TestSpecToInputShortName(t *testing.T) {
	input, label, err := specToInput("short:FestiveFontEmoji")
	if err != nil {
		t.Fatalf("specToInput short: %v", err)
	}
	short, ok := input.(*tg.InputStickerSetShortName)
	if !ok {
		t.Fatalf("input = %T, want short name", input)
	}
	if short.ShortName != "FestiveFontEmoji" || label != "FestiveFontEmoji" {
		t.Fatalf("short input = (%q, %q), want FestiveFontEmoji", short.ShortName, label)
	}
}

func TestCompleteExistingFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "doc.tgs")
	if completeExistingFile(path, 4) {
		t.Fatal("missing file reported complete")
	}
	if err := os.WriteFile(path, []byte("tgs!"), 0o644); err != nil {
		t.Fatalf("write temp doc: %v", err)
	}
	if !completeExistingFile(path, 4) {
		t.Fatal("matching file reported incomplete")
	}
	if completeExistingFile(path, 5) {
		t.Fatal("mismatched file reported complete")
	}
}

func TestMapThumbPreservesRealPreviewMetadata(t *testing.T) {
	pathBytes := []byte{1, 2, 3}
	tests := []struct {
		name         string
		input        tg.PhotoSizeClass
		wantType     string
		wantDownload string
		wantBytes    string
	}{
		{name: "downloadable", input: &tg.PhotoSize{Type: "m", W: 72, H: 72, Size: 44}, wantType: "PhotoSize", wantDownload: "m"},
		{name: "path", input: &tg.PhotoPathSize{Type: "j", Bytes: pathBytes}, wantType: "PhotoPathSize", wantBytes: hex.EncodeToString(pathBytes)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, download := mapThumb(tt.input)
			if got.Type != tt.wantType || download != tt.wantDownload || got.Bytes != tt.wantBytes {
				t.Fatalf("mapThumb = %+v download=%q", got, download)
			}
		})
	}
}

func TestMapFeaturedCatalogKeepsTraceableSetReferences(t *testing.T) {
	full := &tg.MessagesFeaturedStickers{
		Hash:  99,
		Count: 2,
		Sets: []tg.StickerSetCoveredClass{
			&tg.StickerSetNoCovered{Set: tg.StickerSet{
				ID: 11, AccessHash: 22, Title: "Official", ShortName: "OfficialSet",
				Count: 3, Hash: 44, Official: true,
			}},
			&tg.StickerSetNoCovered{Set: tg.StickerSet{ID: 33}},
		},
	}
	got := mapFeaturedCatalog("messages.getFeaturedStickers", full)
	if got.APICall != "messages.getFeaturedStickers" || got.Hash != 99 || got.Count != 2 {
		t.Fatalf("catalog header = %+v", got)
	}
	if len(got.Sets) != 1 {
		t.Fatalf("usable sets = %d, want 1", len(got.Sets))
	}
	set := got.Sets[0]
	if set.ID != 11 || set.AccessHash != 22 || set.ShortName != "OfficialSet" || !set.Official {
		t.Fatalf("set = %+v", set)
	}
}
