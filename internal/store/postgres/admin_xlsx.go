package postgres

import (
	"archive/zip"
	"bufio"
	"encoding/xml"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"unicode/utf8"
)

const excelWorksheetMaxRows = 1_048_576

type xlsxColumn struct {
	Header string
	Width  float64
}

type xlsxSheet struct {
	name     string
	columns  []xlsxColumn
	path     string
	file     *os.File
	buffer   *bufio.Writer
	rowCount int
}

type xlsxWorkbook struct {
	sheets      []*xlsxSheet
	maxDataRows int
}

type xlsxTableWriter struct {
	workbook *xlsxWorkbook
	baseName string
	columns  []xlsxColumn
	part     int
	sheet    *xlsxSheet
}

func newXLSXWorkbook(maxDataRows int) *xlsxWorkbook {
	if maxDataRows <= 0 || maxDataRows > excelWorksheetMaxRows-1 {
		maxDataRows = excelWorksheetMaxRows - 1
	}
	return &xlsxWorkbook{maxDataRows: maxDataRows}
}

func (w *xlsxWorkbook) newTable(baseName string, columns []xlsxColumn) (*xlsxTableWriter, error) {
	table := &xlsxTableWriter{workbook: w, baseName: baseName, columns: append([]xlsxColumn(nil), columns...)}
	if err := table.nextSheet(); err != nil {
		return nil, err
	}
	return table, nil
}

func (t *xlsxTableWriter) nextSheet() error {
	t.part++
	name := t.baseName
	if t.part > 1 {
		name += strconv.Itoa(t.part)
	}
	name = uniqueXLSXSheetName(cleanXLSXSheetName(name), t.workbook.sheets)
	file, err := os.CreateTemp("", "telesrv-admin-export-sheet-*.xml")
	if err != nil {
		return err
	}
	sheet := &xlsxSheet{name: name, columns: append([]xlsxColumn(nil), t.columns...), path: file.Name(), file: file, buffer: bufio.NewWriterSize(file, 64<<10)}
	t.workbook.sheets = append(t.workbook.sheets, sheet)
	t.sheet = sheet
	headers := make([]string, len(t.columns))
	for i, column := range t.columns {
		headers[i] = column.Header
	}
	return sheet.writeRow(headers, 1)
}

func (t *xlsxTableWriter) Write(values []string) error {
	if t.sheet.rowCount-1 >= t.workbook.maxDataRows {
		if err := t.nextSheet(); err != nil {
			return err
		}
	}
	return t.sheet.writeRow(values, 2)
}

func (s *xlsxSheet) writeRow(values []string, style int) error {
	if len(values) != len(s.columns) {
		return fmt.Errorf("xlsx row has %d values for %d columns", len(values), len(s.columns))
	}
	s.rowCount++
	if _, err := fmt.Fprintf(s.buffer, `<row r="%d">`, s.rowCount); err != nil {
		return err
	}
	for i, value := range values {
		cell := excelColumnName(i+1) + strconv.Itoa(s.rowCount)
		if _, err := fmt.Fprintf(s.buffer, `<c r="%s" s="%d" t="inlineStr"><is><t xml:space="preserve">`, cell, style); err != nil {
			return err
		}
		if err := xml.EscapeText(s.buffer, []byte(cleanXLSXText(value))); err != nil {
			return err
		}
		if _, err := io.WriteString(s.buffer, `</t></is></c>`); err != nil {
			return err
		}
	}
	_, err := io.WriteString(s.buffer, `</row>`)
	return err
}

func (w *xlsxWorkbook) Close() {
	for _, sheet := range w.sheets {
		if sheet.buffer != nil {
			_ = sheet.buffer.Flush()
			sheet.buffer = nil
		}
		if sheet.file != nil {
			_ = sheet.file.Close()
			sheet.file = nil
		}
		if sheet.path != "" {
			_ = os.Remove(sheet.path)
			sheet.path = ""
		}
	}
}

func (w *xlsxWorkbook) WriteTempFile() (string, error) {
	if len(w.sheets) == 0 {
		return "", fmt.Errorf("xlsx workbook has no sheets")
	}
	for _, sheet := range w.sheets {
		if sheet.buffer != nil {
			if err := sheet.buffer.Flush(); err != nil {
				return "", err
			}
			sheet.buffer = nil
		}
		if sheet.file != nil {
			if err := sheet.file.Close(); err != nil {
				return "", err
			}
			sheet.file = nil
		}
	}
	file, err := os.CreateTemp("", "telesrv-admin-export-*.xlsx")
	if err != nil {
		return "", err
	}
	path := file.Name()
	remove := true
	defer func() {
		_ = file.Close()
		if remove {
			_ = os.Remove(path)
		}
	}()
	archive := zip.NewWriter(file)
	for i, sheet := range w.sheets {
		entry, err := archive.CreateHeader(&zip.FileHeader{Name: fmt.Sprintf("xl/worksheets/sheet%d.xml", i+1), Method: zip.Deflate})
		if err != nil {
			return "", err
		}
		if err := writeXLSXSheet(entry, sheet); err != nil {
			return "", err
		}
	}
	parts := []struct {
		name    string
		content string
	}{
		{"[Content_Types].xml", xlsxContentTypes(len(w.sheets))},
		{"_rels/.rels", xlsxRootRelationships},
		{"xl/workbook.xml", xlsxWorkbookXML(w.sheets)},
		{"xl/_rels/workbook.xml.rels", xlsxWorkbookRelationships(len(w.sheets))},
		{"xl/styles.xml", xlsxStyles},
		{"docProps/core.xml", xlsxCoreProperties},
		{"docProps/app.xml", xlsxAppProperties},
	}
	for _, part := range parts {
		entry, err := archive.CreateHeader(&zip.FileHeader{Name: part.name, Method: zip.Deflate})
		if err != nil {
			return "", err
		}
		if _, err := io.WriteString(entry, part.content); err != nil {
			return "", err
		}
	}
	if err := archive.Close(); err != nil {
		return "", err
	}
	if err := file.Close(); err != nil {
		return "", err
	}
	remove = false
	return path, nil
}

func writeXLSXSheet(dst io.Writer, sheet *xlsxSheet) error {
	lastColumn := excelColumnName(len(sheet.columns))
	if _, err := io.WriteString(dst, `<?xml version="1.0" encoding="UTF-8" standalone="yes"?><worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><sheetViews><sheetView workbookViewId="0"><pane ySplit="1" topLeftCell="A2" activePane="bottomLeft" state="frozen"/></sheetView></sheetViews><sheetFormatPr defaultRowHeight="15"/><cols>`); err != nil {
		return err
	}
	for i, column := range sheet.columns {
		width := column.Width
		if width < 8 {
			width = 8
		}
		if width > 80 {
			width = 80
		}
		if _, err := fmt.Fprintf(dst, `<col min="%d" max="%d" width="%.1f" customWidth="1"/>`, i+1, i+1, width); err != nil {
			return err
		}
	}
	if _, err := io.WriteString(dst, `</cols><sheetData>`); err != nil {
		return err
	}
	source, err := os.Open(sheet.path)
	if err != nil {
		return err
	}
	_, copyErr := io.Copy(dst, source)
	closeErr := source.Close()
	if copyErr != nil {
		return copyErr
	}
	if closeErr != nil {
		return closeErr
	}
	_, err = fmt.Fprintf(dst, `</sheetData><autoFilter ref="A1:%s%d"/></worksheet>`, lastColumn, sheet.rowCount)
	return err
}

func cleanXLSXText(value string) string {
	value = strings.ToValidUTF8(value, "�")
	return strings.Map(func(r rune) rune {
		if r == '\t' || r == '\n' || r == '\r' || r >= 0x20 {
			return r
		}
		return -1
	}, value)
}

func cleanXLSXSheetName(value string) string {
	value = strings.TrimSpace(value)
	value = strings.Map(func(r rune) rune {
		if strings.ContainsRune(`[]:*?/\\`, r) || r < 0x20 {
			return '_'
		}
		return r
	}, value)
	value = strings.Trim(value, "'")
	if value == "" {
		value = "工作表"
	}
	runes := []rune(value)
	if len(runes) > 31 {
		value = string(runes[:31])
	}
	return value
}

func uniqueXLSXSheetName(name string, sheets []*xlsxSheet) string {
	used := make(map[string]struct{}, len(sheets))
	for _, sheet := range sheets {
		used[strings.ToLower(sheet.name)] = struct{}{}
	}
	if _, exists := used[strings.ToLower(name)]; !exists {
		return name
	}
	for suffix := 2; ; suffix++ {
		tail := strconv.Itoa(suffix)
		runes := []rune(name)
		if len(runes)+utf8.RuneCountInString(tail) > 31 {
			runes = runes[:31-utf8.RuneCountInString(tail)]
		}
		candidate := string(runes) + tail
		if _, exists := used[strings.ToLower(candidate)]; !exists {
			return candidate
		}
	}
}

func excelColumnName(column int) string {
	var name [8]byte
	position := len(name)
	for column > 0 {
		column--
		position--
		name[position] = byte('A' + column%26)
		column /= 26
	}
	return string(name[position:])
}

func xlsxContentTypes(sheetCount int) string {
	var out strings.Builder
	out.WriteString(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?><Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/><Default Extension="xml" ContentType="application/xml"/><Override PartName="/xl/workbook.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.sheet.main+xml"/><Override PartName="/xl/styles.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.styles+xml"/>`)
	for i := 1; i <= sheetCount; i++ {
		fmt.Fprintf(&out, `<Override PartName="/xl/worksheets/sheet%d.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.worksheet+xml"/>`, i)
	}
	out.WriteString(`<Override PartName="/docProps/core.xml" ContentType="application/vnd.openxmlformats-package.core-properties+xml"/><Override PartName="/docProps/app.xml" ContentType="application/vnd.openxmlformats-officedocument.extended-properties+xml"/></Types>`)
	return out.String()
}

func xlsxWorkbookXML(sheets []*xlsxSheet) string {
	var out strings.Builder
	out.WriteString(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?><workbook xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"><bookViews><workbookView/></bookViews><sheets>`)
	for i, sheet := range sheets {
		fmt.Fprintf(&out, `<sheet name="`)
		_ = xml.EscapeText(&out, []byte(sheet.name))
		fmt.Fprintf(&out, `" sheetId="%d" r:id="rId%d"/>`, i+1, i+1)
	}
	out.WriteString(`</sheets></workbook>`)
	return out.String()
}

func xlsxWorkbookRelationships(sheetCount int) string {
	var out strings.Builder
	out.WriteString(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?><Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">`)
	for i := 1; i <= sheetCount; i++ {
		fmt.Fprintf(&out, `<Relationship Id="rId%d" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/worksheet" Target="worksheets/sheet%d.xml"/>`, i, i)
	}
	fmt.Fprintf(&out, `<Relationship Id="rId%d" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/styles" Target="styles.xml"/>`, sheetCount+1)
	out.WriteString(`</Relationships>`)
	return out.String()
}

const xlsxRootRelationships = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?><Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="xl/workbook.xml"/><Relationship Id="rId2" Type="http://schemas.openxmlformats.org/package/2006/relationships/metadata/core-properties" Target="docProps/core.xml"/><Relationship Id="rId3" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/extended-properties" Target="docProps/app.xml"/></Relationships>`

const xlsxStyles = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?><styleSheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><fonts count="2"><font><sz val="11"/><name val="Microsoft YaHei"/></font><font><b/><sz val="11"/><color rgb="FF1F2937"/><name val="Microsoft YaHei"/></font></fonts><fills count="3"><fill><patternFill patternType="none"/></fill><fill><patternFill patternType="gray125"/></fill><fill><patternFill patternType="solid"><fgColor rgb="FFDCEAF7"/><bgColor indexed="64"/></patternFill></fill></fills><borders count="2"><border><left/><right/><top/><bottom/><diagonal/></border><border><left style="thin"><color rgb="FFD1D5DB"/></left><right style="thin"><color rgb="FFD1D5DB"/></right><top style="thin"><color rgb="FFD1D5DB"/></top><bottom style="thin"><color rgb="FFD1D5DB"/></bottom><diagonal/></border></borders><cellStyleXfs count="1"><xf numFmtId="0" fontId="0" fillId="0" borderId="0"/></cellStyleXfs><cellXfs count="3"><xf numFmtId="0" fontId="0" fillId="0" borderId="0" xfId="0"/><xf numFmtId="0" fontId="1" fillId="2" borderId="1" xfId="0" applyFont="1" applyFill="1" applyBorder="1" applyAlignment="1"><alignment vertical="center" wrapText="1"/></xf><xf numFmtId="49" fontId="0" fillId="0" borderId="1" xfId="0" applyNumberFormat="1" applyBorder="1" applyAlignment="1"><alignment vertical="top" wrapText="1"/></xf></cellXfs><cellStyles count="1"><cellStyle name="Normal" xfId="0" builtinId="0"/></cellStyles></styleSheet>`

const xlsxCoreProperties = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?><cp:coreProperties xmlns:cp="http://schemas.openxmlformats.org/package/2006/metadata/core-properties" xmlns:dc="http://purl.org/dc/elements/1.1/"><dc:creator>TZ Admin</dc:creator><dc:title>聊天记录导出</dc:title></cp:coreProperties>`

const xlsxAppProperties = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?><Properties xmlns="http://schemas.openxmlformats.org/officeDocument/2006/extended-properties"><Application>TZ Admin</Application></Properties>`
