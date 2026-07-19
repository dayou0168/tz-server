// Command reactionfetch exports the real Telegram available-reaction catalog,
// every referenced Document, and its downloadable file locations into the
// layout consumed by internal/app/files.SeedMedia.
//
// It deliberately has no generated fallback assets. An authorized Telegram
// session is required (the same SESSION file used by appearancefetch and
// stickerfetch may be reused).
package main

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/iamxvbaba/td/telegram"
	"github.com/iamxvbaba/td/telegram/downloader"
	"github.com/iamxvbaba/td/tg"
)

const (
	tdesktopAPIID   = 17349
	tdesktopAPIHash = "344583e45741c457fe1862106095a5eb"
)

func sessionPath() string {
	if path := os.Getenv("SESSION"); path != "" {
		return path
	}
	return "/tmp/appearance.session"
}

func apiCredentials() (int, string, error) {
	idRaw := strings.TrimSpace(os.Getenv("API_ID"))
	hash := strings.TrimSpace(os.Getenv("API_HASH"))
	if idRaw == "" && hash == "" {
		return tdesktopAPIID, tdesktopAPIHash, nil
	}
	if idRaw == "" || hash == "" {
		return 0, "", errors.New("API_ID and API_HASH must be provided together")
	}
	id, err := strconv.Atoi(idRaw)
	if err != nil || id <= 0 {
		return 0, "", errors.New("API_ID must be a positive integer")
	}
	return id, hash, nil
}

type attrJSON struct {
	Type              string           `json:"_"`
	W                 int              `json:"w,omitempty"`
	H                 int              `json:"h,omitempty"`
	Alt               string           `json:"alt,omitempty"`
	Mask              bool             `json:"mask,omitempty"`
	Free              bool             `json:"free,omitempty"`
	TextColor         bool             `json:"text_color,omitempty"`
	FileName          string           `json:"file_name,omitempty"`
	Duration          float64          `json:"duration,omitempty"`
	RoundMessage      bool             `json:"round_message,omitempty"`
	SupportsStreaming bool             `json:"supports_streaming,omitempty"`
	Voice             bool             `json:"voice,omitempty"`
	Title             string           `json:"title,omitempty"`
	Performer         string           `json:"performer,omitempty"`
	Stickerset        *inputSetRefJSON `json:"stickerset,omitempty"`
}

type inputSetRefJSON struct {
	ID         int64 `json:"id"`
	AccessHash int64 `json:"access_hash"`
}

type thumbJSON struct {
	Type     string `json:"_"`
	SizeType string `json:"type"`
	W        int    `json:"w,omitempty"`
	H        int    `json:"h,omitempty"`
	Size     int    `json:"size,omitempty"`
	Bytes    string `json:"bytes,omitempty"`
	Sizes    []int  `json:"sizes,omitempty"`
}

type documentJSON struct {
	ID            int64       `json:"id"`
	AccessHash    int64       `json:"access_hash"`
	FileReference string      `json:"file_reference"`
	Date          string      `json:"date"`
	MimeType      string      `json:"mime_type"`
	Size          int64       `json:"size"`
	DCID          int         `json:"dc_id"`
	Attributes    []attrJSON  `json:"attributes"`
	Thumbs        []thumbJSON `json:"thumbs"`
}

type reactionJSON struct {
	Reaction          string        `json:"reaction"`
	Title             string        `json:"title"`
	Inactive          bool          `json:"inactive,omitempty"`
	Premium           bool          `json:"premium,omitempty"`
	StaticIcon        *documentJSON `json:"static_icon"`
	AppearAnimation   *documentJSON `json:"appear_animation"`
	SelectAnimation   *documentJSON `json:"select_animation"`
	ActivateAnimation *documentJSON `json:"activate_animation"`
	EffectAnimation   *documentJSON `json:"effect_animation"`
	AroundAnimation   *documentJSON `json:"around_animation,omitempty"`
	CenterIcon        *documentJSON `json:"center_icon,omitempty"`
}

type exportResult struct {
	Hash      int            `json:"hash"`
	Reactions []reactionJSON `json:"reactions"`
}

type exportFile struct {
	APICall string       `json:"api_call"`
	Result  exportResult `json:"result"`
}

func main() {
	if len(os.Args) != 2 {
		fmt.Fprintln(os.Stderr, "usage: SESSION=/tmp/appearance.session reactionfetch <seed_root>")
		os.Exit(2)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
	defer cancel()
	apiID, apiHash, err := apiCredentials()
	if err != nil {
		fmt.Fprintln(os.Stderr, "ERROR:", err)
		os.Exit(1)
	}
	client := telegram.NewClient(apiID, apiHash, telegram.Options{
		SessionStorage: &telegram.FileSessionStorage{Path: sessionPath()},
	})
	if err := client.Run(ctx, func(ctx context.Context) error {
		status, err := client.Auth().Status(ctx)
		if err != nil {
			return fmt.Errorf("auth status: %w", err)
		}
		if !status.Authorized {
			return errors.New("authorized Telegram session required; use appearancefetch to sign in first")
		}
		return fetchReactions(ctx, client.API(), os.Args[1])
	}); err != nil {
		fmt.Fprintln(os.Stderr, "ERROR:", err)
		os.Exit(1)
	}
}

func fetchReactions(ctx context.Context, api *tg.Client, seedRoot string) error {
	result, err := api.MessagesGetAvailableReactions(ctx, 0)
	if err != nil {
		return fmt.Errorf("messages.getAvailableReactions: %w", err)
	}
	full, ok := result.(*tg.MessagesAvailableReactions)
	if !ok {
		return fmt.Errorf("messages.getAvailableReactions returned %T, want full catalog", result)
	}
	if len(full.Reactions) == 0 {
		return errors.New("messages.getAvailableReactions returned an empty catalog")
	}

	reactionsDir := filepath.Join(seedRoot, "telegram_reactions_export", "reactions")
	globalDir := filepath.Join(seedRoot, "telegram_reactions_export", "global_json")
	if err := os.MkdirAll(reactionsDir, 0o755); err != nil {
		return err
	}
	if err := os.MkdirAll(globalDir, 0o755); err != nil {
		return err
	}

	dl := downloader.NewDownloader()
	documents := make(map[int64]*documentJSON)
	exported := exportFile{APICall: "messages.getAvailableReactions", Result: exportResult{Hash: full.Hash}}
	for index := range full.Reactions {
		reaction, err := exportReaction(ctx, api, dl, reactionsDir, full.Reactions[index], documents)
		if err != nil {
			return fmt.Errorf("reaction %d: %w", index, err)
		}
		exported.Result.Reactions = append(exported.Result.Reactions, reaction)
	}
	if err := validateExport(exported); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(exported, "", "  ")
	if err != nil {
		return err
	}
	metadataPath := filepath.Join(globalDir, "available_reactions_raw.json")
	if err := writeFileAtomic(metadataPath, append(raw, '\n')); err != nil {
		return err
	}
	fmt.Printf("exported reactions=%d documents=%d\n", len(exported.Result.Reactions), len(documents))
	return nil
}

func exportReaction(ctx context.Context, api *tg.Client, dl *downloader.Downloader, dir string, in tg.AvailableReaction, cache map[int64]*documentJSON) (reactionJSON, error) {
	out := reactionJSON{Reaction: in.Reaction, Title: in.Title, Inactive: in.Inactive, Premium: in.Premium}
	required := []struct {
		name string
		src  tg.DocumentClass
		dst  **documentJSON
	}{
		{"static_icon", in.StaticIcon, &out.StaticIcon},
		{"appear_animation", in.AppearAnimation, &out.AppearAnimation},
		{"select_animation", in.SelectAnimation, &out.SelectAnimation},
		{"activate_animation", in.ActivateAnimation, &out.ActivateAnimation},
		{"effect_animation", in.EffectAnimation, &out.EffectAnimation},
	}
	for _, item := range required {
		doc, err := exportDocument(ctx, api, dl, dir, item.src, cache)
		if err != nil {
			return out, fmt.Errorf("%s: %w", item.name, err)
		}
		*item.dst = doc
	}
	optional := []struct {
		name string
		src  tg.DocumentClass
		dst  **documentJSON
	}{
		{"around_animation", in.AroundAnimation, &out.AroundAnimation},
		{"center_icon", in.CenterIcon, &out.CenterIcon},
	}
	for _, item := range optional {
		if item.src == nil {
			continue
		}
		doc, err := exportDocument(ctx, api, dl, dir, item.src, cache)
		if err != nil {
			return out, fmt.Errorf("%s: %w", item.name, err)
		}
		*item.dst = doc
	}
	return out, nil
}

func exportDocument(ctx context.Context, api *tg.Client, dl *downloader.Downloader, dir string, class tg.DocumentClass, cache map[int64]*documentJSON) (*documentJSON, error) {
	doc, ok := class.(*tg.Document)
	if !ok || doc.ID == 0 || doc.AccessHash == 0 || doc.Size <= 0 {
		return nil, fmt.Errorf("invalid real document %T", class)
	}
	if cached := cache[doc.ID]; cached != nil {
		return cached, nil
	}
	out := &documentJSON{
		ID:            doc.ID,
		AccessHash:    doc.AccessHash,
		FileReference: hex.EncodeToString(doc.FileReference),
		Date:          time.Unix(int64(doc.Date), 0).UTC().Format(time.RFC3339),
		MimeType:      doc.MimeType,
		Size:          doc.Size,
		DCID:          doc.DCID,
		Attributes:    mapAttrs(doc.Attributes),
	}
	location := &tg.InputDocumentFileLocation{ID: doc.ID, AccessHash: doc.AccessHash, FileReference: doc.FileReference}
	mainPath := filepath.Join(dir, fmt.Sprintf("reaction_doc_%d%s", doc.ID, documentExtension(doc.MimeType)))
	if err := downloadExact(ctx, api, dl, location, mainPath, doc.Size); err != nil {
		return nil, fmt.Errorf("download document %d: %w", doc.ID, err)
	}
	for thumbIndex, thumb := range doc.Thumbs {
		meta, downloadType := mapThumb(thumb)
		if meta.Type == "" {
			continue
		}
		out.Thumbs = append(out.Thumbs, meta)
		if downloadType == "" {
			continue
		}
		thumbLocation := &tg.InputDocumentFileLocation{ID: doc.ID, AccessHash: doc.AccessHash, FileReference: doc.FileReference, ThumbSize: downloadType}
		thumbPath := filepath.Join(dir, fmt.Sprintf("reaction_doc_%d_thumb%d_PhotoSize_type%s_%dx%d.jpg", doc.ID, thumbIndex+1, downloadType, meta.W, meta.H))
		if err := downloadNonEmpty(ctx, api, dl, thumbLocation, thumbPath); err != nil {
			return nil, fmt.Errorf("download document %d thumb %s: %w", doc.ID, downloadType, err)
		}
	}
	cache[doc.ID] = out
	return out, nil
}

func mapAttrs(in []tg.DocumentAttributeClass) []attrJSON {
	out := make([]attrJSON, 0, len(in))
	for _, class := range in {
		switch attr := class.(type) {
		case *tg.DocumentAttributeImageSize:
			out = append(out, attrJSON{Type: "DocumentAttributeImageSize", W: attr.W, H: attr.H})
		case *tg.DocumentAttributeAnimated:
			out = append(out, attrJSON{Type: "DocumentAttributeAnimated"})
		case *tg.DocumentAttributeSticker:
			item := attrJSON{Type: "DocumentAttributeSticker", Alt: attr.Alt, Mask: attr.Mask}
			if set, ok := attr.Stickerset.(*tg.InputStickerSetID); ok {
				item.Stickerset = &inputSetRefJSON{ID: set.ID, AccessHash: set.AccessHash}
			}
			out = append(out, item)
		case *tg.DocumentAttributeCustomEmoji:
			item := attrJSON{Type: "DocumentAttributeCustomEmoji", Alt: attr.Alt, Free: attr.Free, TextColor: attr.TextColor}
			if set, ok := attr.Stickerset.(*tg.InputStickerSetID); ok {
				item.Stickerset = &inputSetRefJSON{ID: set.ID, AccessHash: set.AccessHash}
			}
			out = append(out, item)
		case *tg.DocumentAttributeVideo:
			out = append(out, attrJSON{Type: "DocumentAttributeVideo", W: attr.W, H: attr.H, Duration: attr.Duration, RoundMessage: attr.RoundMessage, SupportsStreaming: attr.SupportsStreaming})
		case *tg.DocumentAttributeFilename:
			out = append(out, attrJSON{Type: "DocumentAttributeFilename", FileName: attr.FileName})
		case *tg.DocumentAttributeAudio:
			out = append(out, attrJSON{Type: "DocumentAttributeAudio", Duration: float64(attr.Duration), Voice: attr.Voice, Title: attr.Title, Performer: attr.Performer})
		}
	}
	return out
}

func mapThumb(class tg.PhotoSizeClass) (thumbJSON, string) {
	switch thumb := class.(type) {
	case *tg.PhotoSize:
		return thumbJSON{Type: "PhotoSize", SizeType: thumb.Type, W: thumb.W, H: thumb.H, Size: thumb.Size}, thumb.Type
	case *tg.PhotoSizeProgressive:
		return thumbJSON{Type: "PhotoSizeProgressive", SizeType: thumb.Type, W: thumb.W, H: thumb.H, Sizes: append([]int(nil), thumb.Sizes...)}, thumb.Type
	case *tg.PhotoCachedSize:
		return thumbJSON{Type: "PhotoCachedSize", SizeType: thumb.Type, W: thumb.W, H: thumb.H, Bytes: hex.EncodeToString(thumb.Bytes)}, ""
	case *tg.PhotoStrippedSize:
		return thumbJSON{Type: "PhotoStrippedSize", SizeType: thumb.Type, Bytes: hex.EncodeToString(thumb.Bytes)}, ""
	case *tg.PhotoPathSize:
		return thumbJSON{Type: "PhotoPathSize", SizeType: thumb.Type, Bytes: hex.EncodeToString(thumb.Bytes)}, ""
	default:
		return thumbJSON{}, ""
	}
}

func documentExtension(mimeType string) string {
	switch strings.ToLower(mimeType) {
	case "application/x-tgsticker":
		return ".tgs"
	case "image/webp":
		return ".webp"
	case "video/webm":
		return ".webm"
	default:
		return ".bin"
	}
}

func downloadExact(ctx context.Context, api *tg.Client, dl *downloader.Downloader, location tg.InputFileLocationClass, path string, size int64) error {
	if info, err := os.Stat(path); err == nil && !info.IsDir() && info.Size() == size {
		return nil
	}
	if err := downloadToFile(ctx, api, dl, location, path); err != nil {
		return err
	}
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	if info.Size() != size {
		return fmt.Errorf("downloaded size %d, want %d", info.Size(), size)
	}
	return nil
}

func downloadNonEmpty(ctx context.Context, api *tg.Client, dl *downloader.Downloader, location tg.InputFileLocationClass, path string) error {
	if info, err := os.Stat(path); err == nil && !info.IsDir() && info.Size() > 0 {
		return nil
	}
	if err := downloadToFile(ctx, api, dl, location, path); err != nil {
		return err
	}
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	if info.Size() == 0 {
		return errors.New("downloaded empty file")
	}
	return nil
}

func downloadToFile(ctx context.Context, api *tg.Client, dl *downloader.Downloader, location tg.InputFileLocationClass, path string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".reaction-download-*")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	defer os.Remove(tmpPath)
	if _, err := dl.Download(api, location).Stream(ctx, tmp); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return os.Rename(tmpPath, path)
}

func writeFileAtomic(path string, data []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".reaction-metadata-*")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	defer os.Remove(tmpPath)
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return os.Rename(tmpPath, path)
}

func validateExport(exported exportFile) error {
	if exported.APICall != "messages.getAvailableReactions" || len(exported.Result.Reactions) == 0 {
		return errors.New("reaction export has no real catalog")
	}
	for index, reaction := range exported.Result.Reactions {
		if reaction.Reaction == "" || reaction.Title == "" {
			return fmt.Errorf("reaction %d is missing identity metadata", index)
		}
		for name, doc := range map[string]*documentJSON{
			"static_icon": reaction.StaticIcon, "appear_animation": reaction.AppearAnimation,
			"select_animation": reaction.SelectAnimation, "activate_animation": reaction.ActivateAnimation,
			"effect_animation": reaction.EffectAnimation,
		} {
			if doc == nil || doc.ID == 0 || doc.AccessHash == 0 || doc.Size <= 0 || doc.MimeType == "" {
				return fmt.Errorf("reaction %d has invalid %s document", index, name)
			}
		}
	}
	return nil
}
