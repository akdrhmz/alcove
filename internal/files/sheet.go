package files

import (
	"archive/zip"
	"bytes"
	"encoding/csv"
	"encoding/xml"
	"errors"
	"io"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

const (
	MaxSheetFileBytes   int64 = 20 << 20 // 20 MiB
	MaxSheetXMLBytes    int64 = 8 << 20  // 8 MiB per XML (or CSV) stream
	DefaultSheetMaxRows       = 80
	DefaultSheetMaxCols       = 20
	MaxSheetCount             = 8
)

// SheetData represents one worksheet or CSV table inside a spreadsheet preview.
type SheetData struct {
	Name string     `json:"name"`
	Rows [][]string `json:"rows"`
}

// SheetPreview is the bounded JSON preview returned for .xlsx, .ods and .csv files.
type SheetPreview struct {
	Name      string      `json:"name"`
	Sheets    []SheetData `json:"sheets"`
	Truncated bool        `json:"truncated"`
}

// ExtractSheetPreview reads a bounded tabular preview from a .xlsx, .ods or .csv file
// inside m.root using only the Go standard library.
func (m *Manager) ExtractSheetPreview(relPath string, maxRows, maxCols int) (SheetPreview, error) {
	if maxRows <= 0 {
		maxRows = DefaultSheetMaxRows
	}
	if maxCols <= 0 {
		maxCols = DefaultSheetMaxCols
	}

	full, _, err := m.Resolve(relPath)
	if err != nil {
		return SheetPreview{}, err
	}
	fi, err := os.Lstat(full)
	if err != nil {
		return SheetPreview{}, err
	}
	if fi.Mode()&os.ModeSymlink != 0 {
		return SheetPreview{}, errors.New("sembolik bağlantı önizlenemez")
	}
	if !fi.Mode().IsRegular() {
		return SheetPreview{}, errors.New("yalnızca normal tablo dosyaları önizlenebilir")
	}
	if fi.Size() > MaxSheetFileBytes {
		return SheetPreview{}, errors.New("tablo boyutu önizleme sınırını (20 MiB) aşıyor")
	}

	baseName := filepath.Base(full)
	ext := strings.ToLower(filepath.Ext(full))

	switch ext {
	case ".csv":
		return extractCSVPreview(full, baseName, maxRows, maxCols)
	case ".xlsx":
		return extractXLSXPreview(full, baseName, maxRows, maxCols)
	case ".ods":
		return extractODSPreview(full, baseName, maxRows, maxCols)
	default:
		return SheetPreview{}, errors.New("desteklenmeyen tablo biçimi (yalnızca .xlsx, .ods ve .csv)")
	}
}

func readZipXMLBounded(files map[string]*zip.File, name string) ([]byte, bool, error) {
	zf, ok := files[name]
	if !ok {
		return nil, false, nil
	}
	if zf.UncompressedSize64 > uint64(MaxSheetXMLBytes) {
		return nil, true, errors.New("tablo XML içeriği güvenlik sınırını (8 MiB) aşıyor")
	}
	rc, err := zf.Open()
	if err != nil {
		return nil, true, err
	}
	defer rc.Close()

	raw, err := io.ReadAll(io.LimitReader(rc, MaxSheetXMLBytes+1))
	if err != nil {
		return nil, true, err
	}
	if int64(len(raw)) > MaxSheetXMLBytes {
		return nil, true, errors.New("tablo XML içeriği güvenlik sınırını (8 MiB) aşıyor")
	}
	return raw, true, nil
}

type xlsxSheetRef struct {
	name string
	path string
}

func extractXLSXPreview(full, baseName string, maxRows, maxCols int) (SheetPreview, error) {
	zr, err := zip.OpenReader(full)
	if err != nil {
		return SheetPreview{}, errors.New("tablo arşivi açılamadı")
	}
	defer zr.Close()

	entries := make(map[string]*zip.File, len(zr.File))
	for _, f := range zr.File {
		norm := strings.TrimPrefix(path.Clean(strings.ReplaceAll(f.Name, "\\", "/")), "/")
		entries[norm] = f
	}

	var sharedStrings []string
	if rawSS, ok, err := readZipXMLBounded(entries, "xl/sharedStrings.xml"); err != nil {
		return SheetPreview{}, err
	} else if ok {
		sharedStrings, err = parseXLSXSharedStrings(rawSS)
		if err != nil {
			return SheetPreview{}, err
		}
	}

	var refs []xlsxSheetRef

	rawWB, hasWB, err := readZipXMLBounded(entries, "xl/workbook.xml")
	if err != nil {
		return SheetPreview{}, err
	}
	if hasWB {
		rels := map[string]string{}
		if rawRels, hasRels, err := readZipXMLBounded(entries, "xl/_rels/workbook.xml.rels"); err != nil {
			return SheetPreview{}, err
		} else if hasRels {
			rels, err = parseXLSXWorkbookRels(rawRels)
			if err != nil {
				return SheetPreview{}, err
			}
		}
		refs, err = parseXLSXWorkbookSheets(rawWB, rels)
		if err != nil {
			return SheetPreview{}, err
		}
	}

	if len(refs) == 0 {
		// Fallback to xl/worksheets/sheet*.xml sorted by name
		var sheetPaths []string
		for name := range entries {
			if strings.HasPrefix(name, "xl/worksheets/") && strings.HasSuffix(strings.ToLower(name), ".xml") {
				sheetPaths = append(sheetPaths, name)
			}
		}
		sort.Slice(sheetPaths, func(i, j int) bool {
			return naturalSheetLess(sheetPaths[i], sheetPaths[j])
		})
		for i, sp := range sheetPaths {
			refs = append(refs, xlsxSheetRef{
				name: "Sayfa " + strconv.Itoa(i+1),
				path: sp,
			})
		}
	}

	truncated := false
	if len(refs) > MaxSheetCount {
		refs = refs[:MaxSheetCount]
		truncated = true
	}

	var sheets []SheetData
	for _, ref := range refs {
		rawSheet, ok, err := readZipXMLBounded(entries, ref.path)
		if err != nil {
			return SheetPreview{}, err
		}
		if !ok {
			continue
		}
		rows, sheetTrunc, err := parseXLSXSheetXML(rawSheet, sharedStrings, maxRows, maxCols)
		if err != nil {
			return SheetPreview{}, err
		}
		if sheetTrunc {
			truncated = true
		}
		name := strings.TrimSpace(ref.name)
		if name == "" {
			name = "Sayfa " + strconv.Itoa(len(sheets)+1)
		}
		sheets = append(sheets, SheetData{Name: name, Rows: rows})
	}

	if len(sheets) == 0 {
		return SheetPreview{}, errors.New("çalışma sayfası bulunamadı")
	}

	return SheetPreview{
		Name:      baseName,
		Sheets:    sheets,
		Truncated: truncated,
	}, nil
}

func naturalSheetLess(a, b string) bool {
	if len(a) != len(b) {
		return len(a) < len(b)
	}
	return a < b
}

func parseXLSXSharedStrings(raw []byte) ([]string, error) {
	dec := xml.NewDecoder(bytes.NewReader(raw))
	var out []string
	var cur strings.Builder
	inSI := false
	inRPh := false
	textDepth := 0

	for {
		tok, err := dec.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, errors.New("sharedStrings XML ayrıştırılamadı")
		}
		switch t := tok.(type) {
		case xml.StartElement:
			switch t.Name.Local {
			case "si":
				inSI = true
				inRPh = false
				textDepth = 0
				cur.Reset()
			case "rPh":
				if inSI {
					inRPh = true
				}
			case "t":
				if inSI && !inRPh {
					textDepth++
				}
			}
		case xml.EndElement:
			switch t.Name.Local {
			case "t":
				if textDepth > 0 {
					textDepth--
				}
			case "rPh":
				inRPh = false
			case "si":
				if inSI {
					out = append(out, cur.String())
					inSI = false
					inRPh = false
					textDepth = 0
				}
			}
		case xml.CharData:
			if inSI && !inRPh && textDepth > 0 {
				cur.Write(t)
			}
		}
	}
	return out, nil
}

func parseXLSXWorkbookRels(raw []byte) (map[string]string, error) {
	dec := xml.NewDecoder(bytes.NewReader(raw))
	rels := map[string]string{}
	for {
		tok, err := dec.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, errors.New("workbook ilişkileri ayrıştırılamadı")
		}
		se, ok := tok.(xml.StartElement)
		if !ok || se.Name.Local != "Relationship" {
			continue
		}
		var id, target, relType string
		for _, a := range se.Attr {
			switch a.Name.Local {
			case "Id":
				id = a.Value
			case "Target":
				target = a.Value
			case "Type":
				relType = a.Value
			}
		}
		if id == "" || target == "" {
			continue
		}
		if relType != "" && !strings.Contains(strings.ToLower(relType), "worksheet") {
			continue
		}
		rels[id] = normalizeXLSXTarget(target)
	}
	return rels, nil
}

func normalizeXLSXTarget(target string) string {
	t := strings.ReplaceAll(strings.TrimSpace(target), "\\", "/")
	if strings.HasPrefix(t, "/") {
		return strings.TrimPrefix(path.Clean(t), "/")
	}
	cleaned := strings.TrimPrefix(path.Clean(path.Join("xl", t)), "/")
	return cleaned
}

func parseXLSXWorkbookSheets(raw []byte, rels map[string]string) ([]xlsxSheetRef, error) {
	dec := xml.NewDecoder(bytes.NewReader(raw))
	var out []xlsxSheetRef
	for {
		tok, err := dec.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, errors.New("workbook XML ayrıştırılamadı")
		}
		se, ok := tok.(xml.StartElement)
		if !ok || se.Name.Local != "sheet" {
			continue
		}
		var name, rid string
		for _, a := range se.Attr {
			switch a.Name.Local {
			case "name":
				name = a.Value
			case "id":
				if rid == "" || a.Name.Space != "" {
					rid = a.Value
				}
			}
		}
		target, ok := rels[rid]
		if !ok || target == "" {
			// Fallback to positional sheetN.xml when rels is absent/missing
			target = "xl/worksheets/sheet" + strconv.Itoa(len(out)+1) + ".xml"
		}
		out = append(out, xlsxSheetRef{name: name, path: target})
	}
	return out, nil
}

// colLettersToIndex converts an Excel cell reference ("B3", "AA12") into a 0-based column index.
// Returns -1 when the reference contains no leading ASCII letters.
func colLettersToIndex(ref string) int {
	col := 0
	seen := false
	for i := 0; i < len(ref); i++ {
		ch := ref[i]
		if ch >= 'a' && ch <= 'z' {
			ch -= 'a' - 'A'
		}
		if ch >= 'A' && ch <= 'Z' {
			col = col*26 + int(ch-'A'+1)
			seen = true
		} else {
			break
		}
	}
	if !seen {
		return -1
	}
	return col - 1
}

func parseXLSXSheetXML(raw []byte, sharedStrings []string, maxRows, maxCols int) ([][]string, bool, error) {
	dec := xml.NewDecoder(bytes.NewReader(raw))
	var rows [][]string
	truncated := false

	inRow := false
	inCell := false
	inVal := false
	inInline := false
	inRPh := false
	inlineTextDepth := 0

	var curRow []string
	var curRowHasData bool
	var curCellRef string
	var curCellType string
	var curVal strings.Builder
	var nextCol int

	flushCell := func() {
		colIdx := colLettersToIndex(curCellRef)
		if colIdx < 0 {
			colIdx = nextCol
		}
		nextCol = colIdx + 1

		val := ""
		switch curCellType {
		case "s":
			rawIdx := strings.TrimSpace(curVal.String())
			if rawIdx != "" {
				if idx, err := strconv.Atoi(rawIdx); err == nil && idx >= 0 && idx < len(sharedStrings) {
					val = sharedStrings[idx]
				}
			}
		case "b":
			rawBool := strings.TrimSpace(curVal.String())
			if rawBool == "1" {
				val = "TRUE"
			} else if rawBool == "0" {
				val = "FALSE"
			} else {
				val = rawBool
			}
		case "inlineStr":
			val = curVal.String()
		default:
			val = curVal.String()
		}
		val = strings.TrimSpace(val)

		if val != "" {
			if colIdx >= maxCols {
				truncated = true
				return
			}
			for len(curRow) <= colIdx {
				curRow = append(curRow, "")
			}
			curRow[colIdx] = val
			curRowHasData = true
		}
	}

	flushRow := func() {
		if !curRowHasData && len(rows) == 0 {
			curRow = nil
			return
		}
		if len(rows) >= maxRows {
			if curRowHasData {
				truncated = true
			}
			curRow = nil
			curRowHasData = false
			return
		}
		rows = append(rows, curRow)
		curRow = nil
		curRowHasData = false
	}

	for {
		tok, err := dec.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, false, errors.New("çalışma sayfası XML ayrıştırılamadı")
		}
		switch t := tok.(type) {
		case xml.StartElement:
			switch t.Name.Local {
			case "row":
				inRow = true
				curRow = nil
				curRowHasData = false
				nextCol = 0
			case "c":
				if inRow {
					inCell = true
					inVal = false
					inInline = false
					inRPh = false
					inlineTextDepth = 0
					curCellRef = ""
					curCellType = ""
					curVal.Reset()
					for _, a := range t.Attr {
						switch a.Name.Local {
						case "r":
							curCellRef = a.Value
						case "t":
							curCellType = a.Value
						}
					}
				}
			case "v":
				if inCell && curCellType != "inlineStr" {
					inVal = true
				}
			case "is":
				if inCell {
					inInline = true
					inRPh = false
				}
			case "rPh":
				if inInline {
					inRPh = true
				}
			case "t":
				if inInline && !inRPh {
					inlineTextDepth++
				}
			}
		case xml.EndElement:
			switch t.Name.Local {
			case "t":
				if inlineTextDepth > 0 {
					inlineTextDepth--
				}
			case "rPh":
				inRPh = false
			case "is":
				inInline = false
				inRPh = false
				inlineTextDepth = 0
			case "v":
				inVal = false
			case "c":
				if inCell {
					flushCell()
					inCell = false
					inVal = false
					inInline = false
					inRPh = false
					inlineTextDepth = 0
				}
			case "row":
				if inRow {
					flushRow()
					inRow = false
				}
			}
		case xml.CharData:
			if inCell && (inVal || (inInline && !inRPh && inlineTextDepth > 0)) {
				curVal.Write(t)
			}
		}
	}

	return normalizeSheetRows(rows, maxCols), truncated, nil
}

func extractODSPreview(full, baseName string, maxRows, maxCols int) (SheetPreview, error) {
	zr, err := zip.OpenReader(full)
	if err != nil {
		return SheetPreview{}, errors.New("tablo arşivi açılamadı")
	}
	defer zr.Close()

	entries := make(map[string]*zip.File, len(zr.File))
	for _, f := range zr.File {
		norm := strings.TrimPrefix(path.Clean(strings.ReplaceAll(f.Name, "\\", "/")), "/")
		entries[norm] = f
	}

	raw, ok, err := readZipXMLBounded(entries, "content.xml")
	if err != nil {
		return SheetPreview{}, err
	}
	if !ok {
		return SheetPreview{}, errors.New("tablo içeriği bulunamadı (content.xml)")
	}

	sheets, truncated, err := parseODSContentXML(raw, maxRows, maxCols)
	if err != nil {
		return SheetPreview{}, err
	}
	if len(sheets) == 0 {
		return SheetPreview{}, errors.New("çalışma sayfası bulunamadı")
	}

	return SheetPreview{
		Name:      baseName,
		Sheets:    sheets,
		Truncated: truncated,
	}, nil
}

func parseODSContentXML(raw []byte, maxRows, maxCols int) ([]SheetData, bool, error) {
	dec := xml.NewDecoder(bytes.NewReader(raw))
	var sheets []SheetData
	truncated := false

	inTable := false
	skipTable := false
	curTableName := ""
	var curRows [][]string

	inRow := false
	rowRepeat := 1
	var curRow []string
	var curRowHasData bool
	colIdx := 0

	inCell := false
	cellRepeat := 1
	paraDepth := 0
	var curCellText strings.Builder

	// Repeat counters come straight from the uploaded XML. Cap them at the
	// preview limits before any arithmetic so huge values (e.g. MaxInt64)
	// cannot overflow the row/column bounds checks.
	repeatCap := maxRows
	if maxCols > repeatCap {
		repeatCap = maxCols
	}
	repeatCap++
	attrInt := func(attrs []xml.Attr, local string, def int) int {
		for _, a := range attrs {
			if a.Name.Local == local {
				if n, err := strconv.Atoi(a.Value); err == nil && n > 0 {
					if n > repeatCap {
						n = repeatCap
					}
					return n
				}
			}
		}
		return def
	}

	for {
		tok, err := dec.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, false, errors.New("tablo XML ayrıştırılamadı")
		}
		switch t := tok.(type) {
		case xml.StartElement:
			switch t.Name.Local {
			case "table":
				inTable = true
				if len(sheets) >= MaxSheetCount {
					skipTable = true
					truncated = true
					continue
				}
				skipTable = false
				curTableName = ""
				curRows = nil
				for _, a := range t.Attr {
					if a.Name.Local == "name" {
						curTableName = a.Value
						break
					}
				}
			case "table-row":
				if inTable && !skipTable {
					inRow = true
					rowRepeat = attrInt(t.Attr, "number-rows-repeated", 1)
					curRow = nil
					curRowHasData = false
					colIdx = 0
				}
			case "table-cell", "covered-table-cell":
				if inRow {
					inCell = true
					cellRepeat = attrInt(t.Attr, "number-columns-repeated", 1)
					paraDepth = 0
					curCellText.Reset()
				}
			case "p":
				if inCell {
					if paraDepth == 0 && curCellText.Len() > 0 {
						curCellText.WriteByte(' ')
					}
					paraDepth++
				}
			case "s":
				if inCell && paraDepth > 0 {
					n := attrInt(t.Attr, "c", 1)
					if n > 8 {
						n = 8
					}
					curCellText.WriteString(strings.Repeat(" ", n))
				}
			case "tab":
				if inCell && paraDepth > 0 {
					curCellText.WriteByte('\t')
				}
			case "line-break":
				if inCell && paraDepth > 0 {
					curCellText.WriteByte('\n')
				}
			}
		case xml.EndElement:
			switch t.Name.Local {
			case "p":
				if inCell && paraDepth > 0 {
					paraDepth--
				}
			case "table-cell", "covered-table-cell":
				if inCell {
					val := strings.TrimSpace(curCellText.String())
					if val != "" {
						if colIdx >= maxCols {
							truncated = true
						} else {
							limit := cellRepeat
							if limit > maxCols-colIdx {
								limit = maxCols - colIdx
								truncated = true
							}
							for len(curRow) < colIdx+limit {
								curRow = append(curRow, "")
							}
							for k := 0; k < limit; k++ {
								curRow[colIdx+k] = val
							}
							curRowHasData = true
						}
					}
					// Advance safely without expanding huge empty trailing repeated cells.
					if colIdx < maxCols+1 {
						if cellRepeat > maxCols+1-colIdx {
							colIdx = maxCols + 1
						} else {
							colIdx += cellRepeat
						}
					}
					inCell = false
					paraDepth = 0
				}
			case "table-row":
				if inRow {
					if !curRowHasData {
						// Only preserve internal empty rows when we've already seen data
						if len(curRows) > 0 {
							limit := rowRepeat
							if limit > maxRows-len(curRows) {
								limit = maxRows - len(curRows)
							}
							for k := 0; k < limit; k++ {
								curRows = append(curRows, nil)
							}
						}
					} else {
						limit := rowRepeat
						if limit > maxRows-len(curRows) {
							limit = maxRows - len(curRows)
							truncated = true
						}
						for k := 0; k < limit; k++ {
							rowCopy := make([]string, len(curRow))
							copy(rowCopy, curRow)
							curRows = append(curRows, rowCopy)
						}
					}
					inRow = false
					curRow = nil
					curRowHasData = false
				}
			case "table":
				if inTable {
					if !skipTable {
						name := strings.TrimSpace(curTableName)
						if name == "" {
							name = "Sayfa " + strconv.Itoa(len(sheets)+1)
						}
						sheets = append(sheets, SheetData{
							Name: name,
							Rows: normalizeSheetRows(curRows, maxCols),
						})
					}
					inTable = false
					skipTable = false
					curRows = nil
				}
			}
		case xml.CharData:
			if inCell && paraDepth > 0 {
				curCellText.Write(t)
			}
		}
	}

	return sheets, truncated, nil
}

func extractCSVPreview(full, baseName string, maxRows, maxCols int) (SheetPreview, error) {
	f, err := os.Open(full)
	if err != nil {
		return SheetPreview{}, err
	}
	defer f.Close()

	raw, err := io.ReadAll(io.LimitReader(f, MaxSheetXMLBytes+1))
	if err != nil {
		return SheetPreview{}, err
	}
	truncated := false
	if int64(len(raw)) > MaxSheetXMLBytes {
		raw = raw[:MaxSheetXMLBytes]
		truncated = true
	}
	// Strip UTF-8 BOM if present
	raw = bytes.TrimPrefix(raw, []byte{0xEF, 0xBB, 0xBF})

	delim := detectCSVDelimiter(raw)
	r := csv.NewReader(bytes.NewReader(raw))
	r.Comma = delim
	r.FieldsPerRecord = -1
	r.LazyQuotes = true

	var rows [][]string
	for {
		rec, err := r.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			if len(rows) > 0 {
				truncated = true
				break
			}
			return SheetPreview{}, errors.New("CSV dosyası ayrıştırılamadı")
		}
		hasData := false
		for _, c := range rec {
			if strings.TrimSpace(c) != "" {
				hasData = true
				break
			}
		}
		if !hasData && len(rows) == 0 {
			continue
		}
		if len(rows) >= maxRows {
			if hasData {
				truncated = true
			}
			break
		}
		if len(rec) > maxCols {
			rec = rec[:maxCols]
			truncated = true
		}
		for i := range rec {
			rec[i] = strings.TrimSpace(rec[i])
		}
		rows = append(rows, rec)
	}

	return SheetPreview{
		Name: baseName,
		Sheets: []SheetData{
			{
				Name: strings.TrimSuffix(baseName, filepath.Ext(baseName)),
				Rows: normalizeSheetRows(rows, maxCols),
			},
		},
		Truncated: truncated,
	}, nil
}

func detectCSVDelimiter(raw []byte) rune {
	first := raw
	if idx := bytes.IndexByte(raw, '\n'); idx >= 0 {
		first = raw[:idx]
	}
	commas := bytes.Count(first, []byte{','})
	semis := bytes.Count(first, []byte{';'})
	tabs := bytes.Count(first, []byte{'\t'})
	if semis > commas && semis >= tabs {
		return ';'
	}
	if tabs > commas && tabs > semis {
		return '\t'
	}
	return ','
}

// normalizeSheetRows trims leading/trailing empty rows and pads all rows to the widest
// non-empty column (bounded by maxCols) so previews render as crisp rectangular grids.
func normalizeSheetRows(rows [][]string, maxCols int) [][]string {
	start := 0
	for start < len(rows) && rowIsEmpty(rows[start]) {
		start++
	}
	end := len(rows)
	for end > start && rowIsEmpty(rows[end-1]) {
		end--
	}
	if start >= end {
		return [][]string{}
	}
	trimmed := rows[start:end]

	width := 0
	for _, r := range trimmed {
		for c := len(r) - 1; c >= 0; c-- {
			if strings.TrimSpace(r[c]) != "" {
				if c+1 > width {
					width = c + 1
				}
				break
			}
		}
	}
	if width > maxCols {
		width = maxCols
	}
	if width == 0 {
		return [][]string{}
	}

	out := make([][]string, len(trimmed))
	for i, r := range trimmed {
		row := make([]string, width)
		n := len(r)
		if n > width {
			n = width
		}
		copy(row, r[:n])
		out[i] = row
	}
	return out
}

func rowIsEmpty(r []string) bool {
	for _, c := range r {
		if strings.TrimSpace(c) != "" {
			return false
		}
	}
	return true
}
