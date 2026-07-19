package main

import "testing"

func TestAPICredentialsEnvironmentOverride(t *testing.T) {
	t.Setenv("API_ID", "12345")
	t.Setenv("API_HASH", "temporary-hash")
	id, hash, err := apiCredentials()
	if err != nil || id != 12345 || hash != "temporary-hash" {
		t.Fatalf("apiCredentials() = (%d, %q, %v)", id, hash, err)
	}
}

func TestAPICredentialsRejectsPartialOverride(t *testing.T) {
	t.Setenv("API_ID", "12345")
	t.Setenv("API_HASH", "")
	if _, _, err := apiCredentials(); err == nil {
		t.Fatal("partial API credential override accepted")
	}
}

func TestValidateExportRejectsDocumentEmptyPlaceholder(t *testing.T) {
	exported := exportFile{
		APICall: "messages.getAvailableReactions",
		Result: exportResult{Reactions: []reactionJSON{{
			Reaction: "test",
			Title:    "Test",
			StaticIcon: &documentJSON{
				ID: 900000000000000001,
			},
		}}},
	}
	if err := validateExport(exported); err == nil {
		t.Fatal("DocumentEmpty-style metadata passed real-material validation")
	}
}

func TestValidateExportAcceptsCompleteRealDocuments(t *testing.T) {
	doc := func(id int64) *documentJSON {
		return &documentJSON{ID: id, AccessHash: id + 100, Size: 4, MimeType: "application/x-tgsticker"}
	}
	exported := exportFile{
		APICall: "messages.getAvailableReactions",
		Result: exportResult{Reactions: []reactionJSON{{
			Reaction:          "test",
			Title:             "Test",
			StaticIcon:        doc(1),
			AppearAnimation:   doc(2),
			SelectAnimation:   doc(3),
			ActivateAnimation: doc(4),
			EffectAnimation:   doc(5),
		}}},
	}
	if err := validateExport(exported); err != nil {
		t.Fatalf("validate complete export: %v", err)
	}
}

func TestDocumentExtension(t *testing.T) {
	tests := map[string]string{
		"application/x-tgsticker":  ".tgs",
		"image/webp":               ".webp",
		"video/webm":               ".webm",
		"application/octet-stream": ".bin",
	}
	for mimeType, want := range tests {
		if got := documentExtension(mimeType); got != want {
			t.Fatalf("documentExtension(%q) = %q, want %q", mimeType, got, want)
		}
	}
}
