package files

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

const (
	MaxDocFileBytes        int64 = 20 << 20 // 20 MiB
	MaxDocXMLBytes         int64 = 4 << 20  // 4 MiB
	DefaultDocPreviewChars       = 24000
	EmptyDocPreviewText          = "(Belgede okunabilir metin bulunamadı)"
)

// ExtractDocumentPreview extracts plain-text paragraphs from a .docx or .odt file
// inside m.root using only the Go standard library (archive/zip + encoding/xml).
func (m *Manager) ExtractDocumentPreview(relPath string, maxChars int) (string, error) {
	if maxChars <= 0 {
		maxChars = DefaultDocPreviewChars
	}
	full, _, err := m.Resolve(relPath)
	if err != nil {
		return "", err
	}
	fi, err := os.Lstat(full)
	if err != nil {
		return "", err
	}
	if fi.Mode()&os.ModeSymlink != 0 {
		return "", errors.New("sembolik bağlantı önizlenemez")
	}
	if !fi.Mode().IsRegular() {
		return "", errors.New("yalnızca normal belge dosyaları önizlenebilir")
	}
	if fi.Size() > MaxDocFileBytes {
		return "", errors.New("belge boyutu önizleme sınırını (20 MiB) aşıyor")
	}

	ext := strings.ToLower(filepath.Ext(full))
	var targetXML string
	var isODT bool
	switch ext {
	case ".docx":
		targetXML = "word/document.xml"
	case ".odt":
		targetXML = "content.xml"
		isODT = true
	default:
		return "", errors.New("desteklenmeyen belge biçimi (yalnızca .docx ve .odt)")
	}

	zr, err := zip.OpenReader(full)
	if err != nil {
		return "", errors.New("belge arşivi açılamadı")
	}
	defer zr.Close()

	var xmlFile *zip.File
	for _, f := range zr.File {
		if f.Name == targetXML {
			xmlFile = f
			break
		}
	}
	if xmlFile == nil {
		return "", errors.New("belge içeriği bulunamadı (" + targetXML + ")")
	}
	if xmlFile.UncompressedSize64 > uint64(MaxDocXMLBytes) {
		return "", errors.New("belge XML içeriği güvenlik sınırını (4 MiB) aşıyor")
	}

	rc, err := xmlFile.Open()
	if err != nil {
		return "", err
	}
	defer rc.Close()

	raw, err := io.ReadAll(io.LimitReader(rc, MaxDocXMLBytes+1))
	if err != nil {
		return "", err
	}
	if int64(len(raw)) > MaxDocXMLBytes {
		return "", errors.New("belge XML içeriği güvenlik sınırını (4 MiB) aşıyor")
	}

	var text string
	if isODT {
		text, err = parseODTXML(raw, maxChars)
	} else {
		text, err = parseDOCXXML(raw, maxChars)
	}
	if err != nil {
		return "", err
	}
	if text == "" {
		return EmptyDocPreviewText, nil
	}
	return text, nil
}

func parseDOCXXML(raw []byte, maxChars int) (string, error) {
	dec := xml.NewDecoder(bytes.NewReader(raw))
	var paragraphs []string
	var cur strings.Builder
	inPara := false
	textDepth := 0
	totalRunes := 0

	flush := func() {
		p := normalizeParagraph(cur.String())
		cur.Reset()
		if p != "" {
			paragraphs = append(paragraphs, p)
			totalRunes += len([]rune(p)) + 2
		}
	}

	for {
		tok, err := dec.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return "", errors.New("belge XML ayrıştırılamadı")
		}
		switch t := tok.(type) {
		case xml.StartElement:
			switch t.Name.Local {
			case "p":
				if inPara {
					flush()
				}
				inPara = true
			case "t":
				if inPara {
					textDepth++
				}
			case "tab":
				if inPara {
					cur.WriteByte('\t')
				}
			case "br", "cr":
				if inPara {
					cur.WriteByte('\n')
				}
			}
		case xml.EndElement:
			switch t.Name.Local {
			case "t":
				if textDepth > 0 {
					textDepth--
				}
			case "p":
				if inPara {
					flush()
					inPara = false
					textDepth = 0
					if totalRunes >= maxChars+2 {
						return joinAndTruncate(paragraphs, maxChars), nil
					}
				}
			}
		case xml.CharData:
			if inPara && textDepth > 0 {
				cur.Write(t)
			}
		}
	}
	if inPara {
		flush()
	}
	return joinAndTruncate(paragraphs, maxChars), nil
}

func parseODTXML(raw []byte, maxChars int) (string, error) {
	dec := xml.NewDecoder(bytes.NewReader(raw))
	var paragraphs []string
	var cur strings.Builder
	paraDepth := 0
	totalRunes := 0

	flush := func() {
		p := normalizeParagraph(cur.String())
		cur.Reset()
		if p != "" {
			paragraphs = append(paragraphs, p)
			totalRunes += len([]rune(p)) + 2
		}
	}

	for {
		tok, err := dec.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return "", errors.New("belge XML ayrıştırılamadı")
		}
		switch t := tok.(type) {
		case xml.StartElement:
			switch t.Name.Local {
			case "p", "h":
				if paraDepth == 0 {
					cur.Reset()
				} else {
					cur.WriteByte('\n')
				}
				paraDepth++
			case "s":
				if paraDepth > 0 {
					count := 1
					for _, attr := range t.Attr {
						if attr.Name.Local == "c" {
							if n, err := strconv.Atoi(attr.Value); err == nil && n > 0 {
								if n > 8 {
									n = 8
								}
								count = n
							}
						}
					}
					cur.WriteString(strings.Repeat(" ", count))
				}
			case "tab":
				if paraDepth > 0 {
					cur.WriteByte('\t')
				}
			case "line-break":
				if paraDepth > 0 {
					cur.WriteByte('\n')
				}
			}
		case xml.EndElement:
			switch t.Name.Local {
			case "p", "h":
				if paraDepth > 0 {
					paraDepth--
					if paraDepth == 0 {
						flush()
						if totalRunes >= maxChars+2 {
							return joinAndTruncate(paragraphs, maxChars), nil
						}
					}
				}
			}
		case xml.CharData:
			if paraDepth > 0 {
				cur.Write(t)
			}
		}
	}
	if paraDepth > 0 {
		flush()
	}
	return joinAndTruncate(paragraphs, maxChars), nil
}

func normalizeParagraph(s string) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")
	lines := strings.Split(s, "\n")
	out := make([]string, 0, len(lines))
	for _, ln := range lines {
		t := strings.TrimSpace(ln)
		if t != "" {
			out = append(out, t)
		}
	}
	return strings.Join(out, "\n")
}

func joinAndTruncate(paragraphs []string, maxChars int) string {
	joined := strings.TrimSpace(strings.Join(paragraphs, "\n\n"))
	if joined == "" {
		return ""
	}
	runes := []rune(joined)
	if len(runes) > maxChars {
		return string(runes[:maxChars])
	}
	return joined
}
