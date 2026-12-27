package files

import (
	"bytes"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestColLettersToIndex(t *testing.T) {
	cases := map[string]int{
		"A1":   0,
		"B3":   1,
		"Z9":   25,
		"AA1":  26,
		"AB10": 27,
		"az2":  51,
		"123":  -1,
		"":     -1,
	}
	for ref, want := range cases {
		if got := colLettersToIndex(ref); got != want {
			t.Errorf("colLettersToIndex(%q) = %d, want %d", ref, got, want)
		}
	}
}

func TestExtractSheetPreview_XLSX(t *testing.T) {
	root := t.TempDir()
	m, err := NewManager(root)
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}

	xlsx := buildZipBytes(t, map[string][]byte{
		"xl/workbook.xml": []byte(`<?xml version="1.0" encoding="UTF-8"?>
<workbook xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships">
  <sheets>
    <sheet name="Mesai" sheetId="1" r:id="rId1"/>
    <sheet name="Özet" sheetId="2" r:id="rId2"/>
  </sheets>
</workbook>`),
		"xl/_rels/workbook.xml.rels": []byte(`<?xml version="1.0" encoding="UTF-8"?>
<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">
  <Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/worksheet" Target="worksheets/sheet1.xml"/>
  <Relationship Id="rId2" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/worksheet" Target="/xl/worksheets/sheet2.xml"/>
</Relationships>`),
		"xl/sharedStrings.xml": []byte(`<?xml version="1.0" encoding="UTF-8"?>
<sst xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main">
  <si><t>Ad</t></si>
  <si><t>Saat</t></si>
  <si><r><t>Ali </t></r><r><t>Y.</t></r></si>
  <si><t>Toplam</t></si>
</sst>`),
		"xl/worksheets/sheet1.xml": []byte(`<?xml version="1.0" encoding="UTF-8"?>
<worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main">
  <sheetData>
    <row r="1"></row>
    <row r="2">
      <c r="A2" t="s"><v>0</v></c>
      <c r="C2" t="s"><v>1</v></c>
    </row>
    <row r="3">
      <c r="A3" t="s"><v>2</v></c>
      <c r="B3" t="inlineStr"><is><t>Aktif</t></is></c>
      <c r="C3"><v>12.5</v></c>
      <c r="D3" t="b"><v>1</v></c>
    </row>
    <row r="4"></row>
  </sheetData>
</worksheet>`),
		"xl/worksheets/sheet2.xml": []byte(`<?xml version="1.0" encoding="UTF-8"?>
<worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main">
  <sheetData>
    <row r="1">
      <c r="A1" t="s"><v>3</v></c>
      <c r="B1"><v>12.5</v></c>
    </row>
  </sheetData>
</worksheet>`),
	})

	p := filepath.Join(root, "fazla mesai.xlsx")
	if err := os.WriteFile(p, xlsx, 0o644); err != nil {
		t.Fatal(err)
	}

	got, err := m.ExtractSheetPreview("fazla mesai.xlsx", 80, 20)
	if err != nil {
		t.Fatalf("ExtractSheetPreview(.xlsx) failed: %v", err)
	}
	if got.Name != "fazla mesai.xlsx" || got.Truncated {
		t.Fatalf("unexpected metadata: name=%q truncated=%v", got.Name, got.Truncated)
	}
	if len(got.Sheets) != 2 {
		t.Fatalf("expected 2 sheets, got %d", len(got.Sheets))
	}
	wantRows0 := [][]string{
		{"Ad", "", "Saat", ""},
		{"Ali Y.", "Aktif", "12.5", "TRUE"},
	}
	if got.Sheets[0].Name != "Mesai" || !reflect.DeepEqual(got.Sheets[0].Rows, wantRows0) {
		t.Fatalf("sheet 0 mismatch:\ngot:  %#v\nwant: %#v", got.Sheets[0], wantRows0)
	}
	wantRows1 := [][]string{{"Toplam", "12.5"}}
	if got.Sheets[1].Name != "Özet" || !reflect.DeepEqual(got.Sheets[1].Rows, wantRows1) {
		t.Fatalf("sheet 1 mismatch:\ngot:  %#v\nwant: %#v", got.Sheets[1], wantRows1)
	}

	// Column/row truncation test
	trunc, err := m.ExtractSheetPreview("fazla mesai.xlsx", 1, 2)
	if err != nil {
		t.Fatalf("trunc extract failed: %v", err)
	}
	if !trunc.Truncated {
		t.Fatal("expected Truncated=true for maxRows=1, maxCols=2")
	}
	if len(trunc.Sheets[0].Rows) != 1 || len(trunc.Sheets[0].Rows[0]) != 1 {
		t.Fatalf("unexpected truncated shape: %#v", trunc.Sheets[0].Rows)
	}
}

func TestExtractSheetPreview_XLSXFallbackNoWorkbook(t *testing.T) {
	root := t.TempDir()
	m, err := NewManager(root)
	if err != nil {
		t.Fatal(err)
	}
	xlsx := buildZipBytes(t, map[string][]byte{
		"xl/worksheets/sheet1.xml": []byte(`<?xml version="1.0"?>
<worksheet><sheetData>
  <row r="1"><c r="A1" t="inlineStr"><is><t>Merhaba</t></is></c><c r="AA1"><v>99</v></c></row>
</sheetData></worksheet>`),
	})
	if err := os.WriteFile(filepath.Join(root, "simple.xlsx"), xlsx, 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := m.ExtractSheetPreview("simple.xlsx", 80, 30)
	if err != nil {
		t.Fatalf("fallback xlsx failed: %v", err)
	}
	if got.Sheets[0].Rows[0][0] != "Merhaba" || got.Sheets[0].Rows[0][26] != "99" {
		t.Fatalf("unexpected fallback row: %#v", got.Sheets[0].Rows[0])
	}
}

func TestExtractSheetPreview_ODS(t *testing.T) {
	root := t.TempDir()
	m, err := NewManager(root)
	if err != nil {
		t.Fatal(err)
	}
	ods := buildZipBytes(t, map[string][]byte{
		"content.xml": []byte(`<?xml version="1.0" encoding="UTF-8"?>
<office:document-content xmlns:office="urn:oasis:names:tc:opendocument:xmlns:office:1.0"
  xmlns:table="urn:oasis:names:tc:opendocument:xmlns:table:1.0"
  xmlns:text="urn:oasis:names:tc:opendocument:xmlns:text:1.0">
  <office:body>
    <office:spreadsheet>
      <table:table table:name="Bütçe">
        <table:table-row>
          <table:table-cell><text:p>Kalem</text:p></table:table-cell>
          <table:table-cell><text:p>Tutar</text:p></table:table-cell>
          <table:table-cell table:number-columns-repeated="1024"/>
        </table:table-row>
        <table:table-row>
          <table:table-cell table:number-columns-repeated="2"><text:p>Aynı</text:p></table:table-cell>
          <table:table-cell><text:p>Not<text:s text:c="2"/>OK</text:p></table:table-cell>
        </table:table-row>
        <table:table-row table:number-rows-repeated="1048576">
          <table:table-cell table:number-columns-repeated="1024"/>
        </table:table-row>
      </table:table>
    </office:spreadsheet>
  </office:body>
</office:document-content>`),
	})
	if err := os.WriteFile(filepath.Join(root, "butce.ods"), ods, 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := m.ExtractSheetPreview("butce.ods", 80, 20)
	if err != nil {
		t.Fatalf("ODS extract failed: %v", err)
	}
	if got.Truncated {
		t.Fatal("trailing empty repeated cells/rows must not mark truncated")
	}
	want := [][]string{
		{"Kalem", "Tutar", ""},
		{"Aynı", "Aynı", "Not  OK"},
	}
	if got.Sheets[0].Name != "Bütçe" || !reflect.DeepEqual(got.Sheets[0].Rows, want) {
		t.Fatalf("ODS mismatch:\ngot:  %#v\nwant: %#v", got.Sheets[0], want)
	}
}

func TestExtractSheetPreview_CSV(t *testing.T) {
	root := t.TempDir()
	m, err := NewManager(root)
	if err != nil {
		t.Fatal(err)
	}
	csvData := "\xEF\xBB\xBFÜrün;Fiyat\nSunucu;12500\nDisk;4200\n"
	if err := os.WriteFile(filepath.Join(root, "liste.csv"), []byte(csvData), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := m.ExtractSheetPreview("liste.csv", 80, 20)
	if err != nil {
		t.Fatalf("CSV extract failed: %v", err)
	}
	want := [][]string{
		{"Ürün", "Fiyat"},
		{"Sunucu", "12500"},
		{"Disk", "4200"},
	}
	if !reflect.DeepEqual(got.Sheets[0].Rows, want) {
		t.Fatalf("CSV mismatch:\ngot:  %#v\nwant: %#v", got.Sheets[0].Rows, want)
	}
}

func TestExtractSheetPreview_SecurityGuards(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	m, err := NewManager(root)
	if err != nil {
		t.Fatal(err)
	}

	valid := buildZipBytes(t, map[string][]byte{
		"xl/worksheets/sheet1.xml": []byte(`<worksheet><sheetData><row r="1"><c r="A1"><v>1</v></c></row></sheetData></worksheet>`),
	})
	outsideFile := filepath.Join(outside, "secret.xlsx")
	if err := os.WriteFile(outsideFile, valid, 0o600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(root, "escape.xlsx")
	if err := os.Symlink(outsideFile, link); err == nil {
		if _, err := m.ExtractSheetPreview("escape.xlsx", 80, 20); err == nil {
			t.Fatal("symlink escape must be rejected")
		}
	}

	if _, err := m.ExtractSheetPreview("../../../etc/secret.xlsx", 80, 20); err == nil {
		t.Fatal("traversal path must fail")
	}

	hugeXML := append([]byte("<worksheet><sheetData><row r=\"1\"><c r=\"A1\" t=\"inlineStr\"><is><t>"), bytes.Repeat([]byte("A"), int(MaxSheetXMLBytes)+1024)...)
	hugeXML = append(hugeXML, []byte("</t></is></c></row></sheetData></worksheet>")...)
	bomb := buildZipBytes(t, map[string][]byte{
		"xl/worksheets/sheet1.xml": hugeXML,
	})
	if err := os.WriteFile(filepath.Join(root, "bomb.xlsx"), bomb, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := m.ExtractSheetPreview("bomb.xlsx", 80, 20); err == nil || !strings.Contains(err.Error(), "8 MiB") {
		t.Fatalf("expected 8 MiB zip-bomb error, got: %v", err)
	}

	if err := os.WriteFile(filepath.Join(root, "not-sheet.txt"), []byte("hi"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := m.ExtractSheetPreview("not-sheet.txt", 80, 20); err == nil {
		t.Fatal("unsupported extension must be rejected")
	}
}
