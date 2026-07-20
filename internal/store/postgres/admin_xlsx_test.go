package postgres

import (
	"archive/zip"
	"encoding/json"
	"io"
	"os"
	"strings"
	"testing"

	"telesrv/internal/domain"
)

func TestXLSXWorkbookReadableLayoutFormulaSafetyAndContinuation(t *testing.T) {
	workbook := newXLSXWorkbook(2)
	defer workbook.Close()
	summary, err := workbook.newTable("会话汇总", []xlsxColumn{{Header: "名称", Width: 20}, {Header: "内容", Width: 60}})
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range [][]string{{"甲", "=SUM(1,1)"}, {"乙", "+cmd"}, {"丙", "@公式"}} {
		if err := summary.Write(row); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := workbook.newTable("聊天记录", []xlsxColumn{{Header: "消息内容", Width: 60}}); err != nil {
		t.Fatal(err)
	}
	path, err := workbook.WriteTempFile()
	if err != nil {
		t.Fatal(err)
	}
	defer os.Remove(path)
	reader, err := zip.OpenReader(path)
	if err != nil {
		t.Fatalf("open generated xlsx: %v", err)
	}
	defer reader.Close()
	parts := map[string]string{}
	for _, file := range reader.File {
		source, err := file.Open()
		if err != nil {
			t.Fatal(err)
		}
		raw, err := io.ReadAll(source)
		_ = source.Close()
		if err != nil {
			t.Fatal(err)
		}
		parts[file.Name] = string(raw)
	}
	workbookXML := parts["xl/workbook.xml"]
	if !strings.Contains(workbookXML, `name="会话汇总"`) || !strings.Contains(workbookXML, `name="会话汇总2"`) || !strings.Contains(workbookXML, `name="聊天记录"`) {
		t.Fatalf("workbook sheet names = %s", workbookXML)
	}
	first := parts["xl/worksheets/sheet1.xml"]
	if !strings.Contains(first, `state="frozen"`) || !strings.Contains(first, `<autoFilter ref="A1:B3"/>`) || !strings.Contains(first, `wrapText="1"`) && !strings.Contains(parts["xl/styles.xml"], `wrapText="1"`) {
		t.Fatalf("sheet layout/styles missing: sheet=%s styles=%s", first, parts["xl/styles.xml"])
	}
	if strings.Contains(first, "<f>") || !strings.Contains(first, `=SUM(1,1)`) || !strings.Contains(first, `+cmd`) {
		t.Fatalf("formula-like values were not stored as inline text: %s", first)
	}
	second := parts["xl/worksheets/sheet2.xml"]
	if !strings.Contains(second, `<autoFilter ref="A1:B2"/>`) || !strings.Contains(second, `@公式`) {
		t.Fatalf("continuation sheet = %s", second)
	}
	if !strings.Contains(parts["[Content_Types].xml"], "spreadsheetml.sheet.main+xml") {
		t.Fatal("xlsx content types missing workbook declaration")
	}
}

func TestCleanXLSXSheetName(t *testing.T) {
	got := cleanXLSXSheetName("'[坏:*?名]/\\abcdefghijklmnopqrstuvwxyz'")
	if strings.ContainsAny(got, `[]:*?/\\`) || len([]rune(got)) > 31 || got == "" {
		t.Fatalf("clean sheet name = %q", got)
	}
}

func TestExportMediaPlaceholderReadableKinds(t *testing.T) {
	mediaJSON := func(media domain.MessageMedia) []byte {
		raw, err := json.Marshal(media)
		if err != nil {
			t.Fatal(err)
		}
		return raw
	}
	tests := []struct {
		name  string
		media domain.MessageMedia
		want  string
	}{
		{"photo", domain.MessageMedia{Kind: domain.MessageMediaKindPhoto, Photo: &domain.Photo{}}, "[图片]"},
		{"voice", domain.MessageMedia{Kind: domain.MessageMediaKindDocument, Voice: true, Document: &domain.Document{}}, "[音频]"},
		{"video", domain.MessageMedia{Kind: domain.MessageMediaKindDocument, Video: true, Document: &domain.Document{}}, "[视频]"},
		{"sticker", domain.MessageMedia{Kind: domain.MessageMediaKindDocument, Document: &domain.Document{Attributes: []domain.DocumentAttribute{{Kind: domain.DocAttrSticker}}}}, "[贴纸]"},
		{"gif", domain.MessageMedia{Kind: domain.MessageMediaKindDocument, Document: &domain.Document{Attributes: []domain.DocumentAttribute{{Kind: domain.DocAttrAnimated}}}}, "[GIF]"},
		{"filename", domain.MessageMedia{Kind: domain.MessageMediaKindDocument, Document: &domain.Document{Attributes: []domain.DocumentAttribute{{Kind: domain.DocAttrFilename, FileName: "报告].pdf"}}}}, "[报告).pdf]"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := exportMediaPlaceholder(mediaJSON(test.media)); got != test.want {
				t.Fatalf("placeholder=%q want=%q", got, test.want)
			}
		})
	}
}
