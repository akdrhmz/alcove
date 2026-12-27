package files

import (
	"archive/zip"
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func buildZipBytes(t *testing.T, files map[string][]byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, content := range files {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatalf("zip create %s: %v", name, err)
		}
		if _, err := w.Write(content); err != nil {
			t.Fatalf("zip write %s: %v", name, err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatalf("zip close: %v", err)
	}
	return buf.Bytes()
}

func TestExtractDocumentPreview_DOCXAndODT(t *testing.T) {
	root := t.TempDir()
	m, err := NewManager(root)
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}

	docxData := buildZipBytes(t, map[string][]byte{
		"word/document.xml": []byte(`<?xml version="1.0" encoding="UTF-8"?>
<w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main">
  <w:body>
    <w:p><w:r><w:t>Merhaba </w:t></w:r><w:r><w:t>Alcove!</w:t></w:r></w:p>
    <w:p></w:p>
    <w:p><w:r><w:t>İkinci</w:t><w:br/><w:t>satır</w:t></w:r></w:p>
    <w:p><w:r><w:delText>silinmis</w:delText><w:t>Temiz</w:t></w:r></w:p>
  </w:body>
</w:document>`),
	})
	if err := os.WriteFile(filepath.Join(root, "rapor.docx"), docxData, 0o644); err != nil {
		t.Fatal(err)
	}

	got, err := m.ExtractDocumentPreview("rapor.docx", 24000)
	if err != nil {
		t.Fatalf("DOCX extract failed: %v", err)
	}
	want := "Merhaba Alcove!\n\nİkinci\nsatır\n\nTemiz"
	if got != want {
		t.Fatalf("DOCX text mismatch:\ngot:  %q\nwant: %q", got, want)
	}

	// Truncation check
	trunc, err := m.ExtractDocumentPreview("rapor.docx", 10)
	if err != nil {
		t.Fatalf("DOCX trunc failed: %v", err)
	}
	if len([]rune(trunc)) != 10 {
		t.Fatalf("expected 10 runes, got %d (%q)", len([]rune(trunc)), trunc)
	}

	// Empty document returns placeholder message
	emptyDocx := buildZipBytes(t, map[string][]byte{
		"word/document.xml": []byte(`<?xml version="1.0"?><w:document><w:body><w:p/></w:body></w:document>`),
	})
	if err := os.WriteFile(filepath.Join(root, "bos.docx"), emptyDocx, 0o644); err != nil {
		t.Fatal(err)
	}
	emptyGot, err := m.ExtractDocumentPreview("bos.docx", 0)
	if err != nil {
		t.Fatalf("empty DOCX failed: %v", err)
	}
	if emptyGot != EmptyDocPreviewText {
		t.Fatalf("expected empty placeholder %q, got %q", EmptyDocPreviewText, emptyGot)
	}

	// ODT extraction
	odtData := buildZipBytes(t, map[string][]byte{
		"content.xml": []byte(`<?xml version="1.0" encoding="UTF-8"?>
<office:document-content xmlns:office="urn:oasis:names:tc:opendocument:xmlns:office:1.0" xmlns:text="urn:oasis:names:tc:opendocument:xmlns:text:1.0">
  <office:body>
    <office:text>
      <text:h text:outline-level="1">Başlık</text:h>
      <text:p>İlk<text:s text:c="2"/>paragraf <text:span>devamı</text:span>.</text:p>
      <text:p>Üst<text:line-break/>Alt</text:p>
    </office:text>
  </office:body>
</office:document-content>`),
	})
	if err := os.WriteFile(filepath.Join(root, "notlar.odt"), odtData, 0o644); err != nil {
		t.Fatal(err)
	}
	odtGot, err := m.ExtractDocumentPreview("notlar.odt", 24000)
	if err != nil {
		t.Fatalf("ODT extract failed: %v", err)
	}
	odtWant := "Başlık\n\nİlk  paragraf devamı.\n\nÜst\nAlt"
	if odtGot != odtWant {
		t.Fatalf("ODT text mismatch:\ngot:  %q\nwant: %q", odtGot, odtWant)
	}
}

func TestExtractDocumentPreview_SecurityGuards(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	m, err := NewManager(root)
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}

	validDocx := buildZipBytes(t, map[string][]byte{
		"word/document.xml": []byte(`<?xml version="1.0"?><w:document><w:body><w:p><w:r><w:t>gizli</w:t></w:r></w:p></w:body></w:document>`),
	})
	outsideFile := filepath.Join(outside, "secret.docx")
	if err := os.WriteFile(outsideFile, validDocx, 0o600); err != nil {
		t.Fatal(err)
	}

	// Symlink escape inside root pointing outside must be rejected
	linkInRoot := filepath.Join(root, "escape.docx")
	if err := os.Symlink(outsideFile, linkInRoot); err == nil {
		if _, err := m.ExtractDocumentPreview("escape.docx", 24000); err == nil {
			t.Fatal("symlink escape must be rejected")
		}
	}

	// Traversal path stays jailed (cannot open outside file)
	if _, err := m.ExtractDocumentPreview("../../../etc/secret.docx", 24000); err == nil {
		t.Fatal("missing jailed traversal file must return error")
	}

	// Zip-bomb (uncompressed XML > 4 MiB) must be rejected
	hugeXML := append([]byte("<w:document><w:body><w:p><w:r><w:t>"), bytes.Repeat([]byte("A"), int(MaxDocXMLBytes)+1024)...)
	hugeXML = append(hugeXML, []byte("</w:t></w:r></w:p></w:body></w:document>")...)
	bombData := buildZipBytes(t, map[string][]byte{
		"word/document.xml": hugeXML,
	})
	if err := os.WriteFile(filepath.Join(root, "bomb.docx"), bombData, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := m.ExtractDocumentPreview("bomb.docx", 24000); err == nil || !strings.Contains(err.Error(), "4 MiB") {
		t.Fatalf("expected 4 MiB zip-bomb error, got: %v", err)
	}

	// Unsupported extension rejected
	if err := os.WriteFile(filepath.Join(root, "plain.txt"), []byte("hi"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := m.ExtractDocumentPreview("plain.txt", 24000); err == nil {
		t.Fatal("unsupported extension must be rejected")
	}
}
