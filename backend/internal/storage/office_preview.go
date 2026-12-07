package storage

import (
	"archive/zip"
	"bytes"
	"encoding/binary"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"math"
	"path"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf16"

	xhtml "golang.org/x/net/html"
)

const (
	maxOfficePreviewBytes     = 16 * 1024 * 1024
	maxOfficeZipEntryBytes    = 24 * 1024 * 1024
	maxExcelPreviewSheets     = 16
	maxExcelPreviewRows       = 2000
	maxExcelPreviewCols       = 60
	maxWordPreviewBlocks      = 2500
	ole2EndOfChain            = 0xFFFFFFFE
	ole2FreeSect              = 0xFFFFFFFF
	ole2MaxChainSteps         = 200000
	biffRecBOF5               = 0x0809
	biffRecEOF                = 0x000A
	biffRecFilePass           = 0x002F
	biffRecContinue           = 0x003C
	biffRecBoundsheet         = 0x0085
	biffRecMulRK              = 0x00BD
	biffRecBlank              = 0x0201
	biffRecNumber             = 0x0203
	biffRecLabel              = 0x0204
	biffRecBoolErr            = 0x0205
	biffRecFormula            = 0x0006
	biffRecString             = 0x0207
	biffRecRK                 = 0x027E
	biffRecSST                = 0x00FC
	biffRecLabelSST           = 0x00FD
	biffRecMulBlank           = 0x00BE
	biffRecCodePage           = 0x0042
	biffRecDate1904           = 0x0022
)

// OfficeSheet 描述预览时的单个 Excel 工作表数据
type OfficeSheet struct {
	Name      string     `json:"name"`
	Rows      [][]string `json:"rows"`
	TotalRows int        `json:"totalRows"`
	TotalCols int        `json:"totalCols"`
	Truncated bool       `json:"truncated,omitempty"`
}

// OfficeTextRun 描述 Word 段落中的单个富文本片段
type OfficeTextRun struct {
	Text      string `json:"text"`
	Bold      bool   `json:"bold,omitempty"`
	Italic    bool   `json:"italic,omitempty"`
	Underline bool   `json:"underline,omitempty"`
	Strike    bool   `json:"strike,omitempty"`
	Color     string `json:"color,omitempty"`
}

// OfficeDocBlock 描述 Word 文档的结构化块（标题、段落、列表项、表格）
type OfficeDocBlock struct {
	Type  string          `json:"type"` // "heading" | "paragraph" | "list_item" | "table"
	Level int             `json:"level,omitempty"`
	Text  string          `json:"text,omitempty"`
	Runs  []OfficeTextRun `json:"runs,omitempty"`
	Rows  [][]string      `json:"rows,omitempty"`
}

// OfficePreviewResult 表示 Office 文档结构化预览返回载荷
type OfficePreviewResult struct {
	Kind        string           `json:"kind"` // "excel" | "word"
	FormatLabel string           `json:"formatLabel"`
	Sheets      []OfficeSheet    `json:"sheets,omitempty"`
	Blocks      []OfficeDocBlock `json:"blocks,omitempty"`
	Paragraphs  int              `json:"paragraphs,omitempty"`
	Truncated   bool             `json:"truncated,omitempty"`
	Notice      string           `json:"notice,omitempty"`
}

var (
	hexColorRe  = regexp.MustCompile(`^[0-9a-fA-F]{6}$`)
	cellCoordRe = regexp.MustCompile(`^([A-Za-z]+)(\d+)$`)
)

// ParseOfficePreview 根据文件头魔数与扩展名解析 Excel / Word 为结构化 JSON 预览
func ParseOfficePreview(fileName string, data []byte) (*OfficePreviewResult, error) {
	if len(data) == 0 {
		return nil, errors.New("文件内容为空")
	}
	if len(data) > maxOfficePreviewBytes {
		return nil, fmt.Errorf("文件体积超过 %dMB 预览上限，请下载到本地查看", maxOfficePreviewBytes/(1024*1024))
	}

	ext := strings.ToLower(path.Ext(strings.TrimSpace(fileName)))
	trimmed := bytes.TrimPrefix(data, []byte{0xEF, 0xBB, 0xBF})
	trimmedLeft := bytes.TrimSpace(trimmed)

	// 1. OOXML ZIP 容器 (.xlsx / .docx，及部分误命名的 .xls / .doc)
	if len(data) >= 4 && data[0] == 'P' && data[1] == 'K' && (data[2] == 0x03 || data[2] == 0x05 || data[2] == 0x07) {
		return parseZipOffice(fileName, ext, data)
	}

	// 2. HTML / Excel 2003 SpreadsheetML XML (企业系统常导出为 .xls 或 .doc)
	if len(trimmedLeft) > 0 && trimmedLeft[0] == '<' {
		lowerPrefix := strings.ToLower(string(trimmedLeft[:minInt(len(trimmedLeft), 1024)]))
		if strings.Contains(lowerPrefix, "schemas-microsoft-com:office:spreadsheet") || strings.Contains(lowerPrefix, "<workbook") {
			return parseSpreadsheetMLPreview(trimmed)
		}
		if ext == ".doc" || (strings.Contains(lowerPrefix, "<w:worddocument") || strings.Contains(lowerPrefix, "urn:schemas-microsoft-com:office:word")) {
			return parseHTMLAsWordBlocks("Word 文档 (HTML)", trimmed), nil
		}
		if sheets := parseHTMLTablesAsExcel(trimmed); len(sheets) > 0 {
			return &OfficePreviewResult{
				Kind:        "excel",
				FormatLabel: "Excel 表格 (HTML)",
				Sheets:      sheets,
				Notice:      "检测到 HTML 格式导出的表格文件，已自动解析为工作表视图",
			}, nil
		}
		if ext == ".xls" || ext == ".xlsx" {
			return parseSpreadsheetMLPreview(trimmed)
		}
		return parseHTMLAsWordBlocks("文档预览", trimmed), nil
	}

	// 3. OLE2 CFBF 二进制容器 (经典 .xls / .doc)
	if len(data) >= 8 && bytes.Equal(data[:8], []byte{0xD0, 0xCF, 0x11, 0xE0, 0xA1, 0xB1, 0x1A, 0xE1}) {
		return parseOLE2Office(fileName, ext, data)
	}

	if ext == ".doc" || ext == ".docx" {
		if isMostlyUTF8Text(trimmed) {
			return buildPlainParagraphPreview("文本格式文档", string(trimmed)), nil
		}
		return extractLegacyDocPreview(fileName, data)
	}

	return nil, fmt.Errorf("无法识别该文件结构 (%s)，请点击「下载到本地」查看", ext)
}

func isMostlyUTF8Text(b []byte) bool {
	if len(b) == 0 {
		return false
	}
	sample := b
	if len(sample) > 4096 {
		sample = sample[:4096]
	}
	nullCount := 0
	for _, ch := range sample {
		if ch == 0 {
			nullCount++
		}
	}
	return nullCount == 0
}

func parseZipOffice(fileName, ext string, data []byte) (*OfficePreviewResult, error) {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, fmt.Errorf("解析 Office 压缩包失败: %w", err)
	}

	files := make(map[string]*zip.File, len(zr.File))
	for _, f := range zr.File {
		clean := strings.TrimPrefix(strings.ReplaceAll(f.Name, "\\", "/"), "/")
		files[clean] = f
	}

	if _, ok := files["word/document.xml"]; ok || ext == ".docx" {
		if _, hasWord := files["word/document.xml"]; hasWord {
			return parseDocxFromZip(files)
		}
	}
	if _, ok := files["xl/workbook.xml"]; ok {
		return parseXlsxFromZip(files)
	}
	for name := range files {
		if strings.HasPrefix(name, "xl/worksheets/") && strings.HasSuffix(name, ".xml") {
			return parseXlsxFromZip(files)
		}
	}
	return nil, fmt.Errorf("文件 %s 不是有效的 .xlsx / .docx 文档，请下载到本地打开", fileName)
}

func readZipFileLimited(f *zip.File) ([]byte, error) {
	rc, err := f.Open()
	if err != nil {
		return nil, err
	}
	defer rc.Close()
	data, err := io.ReadAll(io.LimitReader(rc, maxOfficeZipEntryBytes+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > maxOfficeZipEntryBytes {
		return nil, errors.New("文档内部 XML 节点体积过大，超过安全解析限制")
	}
	return data, nil
}

// ---------- DOCX 解析 ----------

func parseDocxFromZip(files map[string]*zip.File) (*OfficePreviewResult, error) {
	docFile, ok := files["word/document.xml"]
	if !ok {
		return nil, errors.New("DOCX 中缺少 word/document.xml")
	}
	rawXML, err := readZipFileLimited(docFile)
	if err != nil {
		return nil, fmt.Errorf("读取 word/document.xml 失败: %w", err)
	}

	dec := xml.NewDecoder(bytes.NewReader(rawXML))
	var blocks []OfficeDocBlock
	paragraphCount := 0
	truncated := false

	inBody := false
	inTable := false
	var currentTableRows [][]string
	var currentTableRow []string
	var inCell bool
	var cellTextBuf strings.Builder

	var inParagraph bool
	var pStyle string
	var pIsList bool
	var pRuns []OfficeTextRun

	var inRun bool
	var rBold, rItalic, rUnderline, rStrike bool
	var rColor string
	var rText strings.Builder

	flushRun := func() {
		txt := rText.String()
		rText.Reset()
		if txt == "" {
			return
		}
		pRuns = append(pRuns, OfficeTextRun{
			Text:      txt,
			Bold:      rBold,
			Italic:    rItalic,
			Underline: rUnderline,
			Strike:    rStrike,
			Color:     rColor,
		})
	}

	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("解析 DOCX XML 失败: %w", err)
		}

		switch el := tok.(type) {
		case xml.StartElement:
			name := el.Name.Local
			if name == "body" {
				inBody = true
				continue
			}
			if !inBody {
				continue
			}
			switch name {
			case "tbl":
				if !inTable {
					inTable = true
					currentTableRows = nil
				}
			case "tr":
				if inTable {
					currentTableRow = nil
				}
			case "tc":
				if inTable {
					inCell = true
					cellTextBuf.Reset()
				}
			case "p":
				if inTable && inCell {
					if cellTextBuf.Len() > 0 {
						cellTextBuf.WriteString("\n")
					}
					continue
				}
				if !inParagraph {
					inParagraph = true
					pStyle = ""
					pIsList = false
					pRuns = nil
				}
			case "pStyle":
				if inParagraph {
					for _, attr := range el.Attr {
						if attr.Name.Local == "val" {
							pStyle = attr.Value
						}
					}
				}
			case "numPr":
				if inParagraph {
					pIsList = true
				}
			case "r":
				if inParagraph && !(inTable && inCell) {
					inRun = true
					rBold = false
					rItalic = false
					rUnderline = false
					rStrike = false
					rColor = ""
					rText.Reset()
				}
			case "b":
				if inRun && !hasFalseVal(el.Attr) {
					rBold = true
				}
			case "i":
				if inRun && !hasFalseVal(el.Attr) {
					rItalic = true
				}
			case "u":
				if inRun {
					val := getAttr(el.Attr, "val")
					if !strings.EqualFold(val, "none") {
						rUnderline = true
					}
				}
			case "strike":
				if inRun && !hasFalseVal(el.Attr) {
					rStrike = true
				}
			case "color":
				if inRun {
					val := strings.TrimPrefix(getAttr(el.Attr, "val"), "#")
					if hexColorRe.MatchString(val) && !strings.EqualFold(val, "000000") && !strings.EqualFold(val, "auto") {
						rColor = "#" + strings.ToUpper(val)
					}
				}
			case "t", "delText":
				if inTable && inCell {
					var inner string
					if err := dec.DecodeElement(&inner, &el); err == nil {
						cellTextBuf.WriteString(inner)
					}
				} else if inRun {
					var inner string
					if err := dec.DecodeElement(&inner, &el); err == nil {
						rText.WriteString(inner)
					}
				}
			case "tab":
				if inTable && inCell {
					cellTextBuf.WriteByte('\t')
				} else if inRun {
					rText.WriteString("    ")
				}
			case "br", "cr":
				if inTable && inCell {
					cellTextBuf.WriteByte('\n')
				} else if inRun {
					rText.WriteByte('\n')
				}
			}

		case xml.EndElement:
			name := el.Name.Local
			if name == "body" {
				inBody = false
				continue
			}
			if !inBody {
				continue
			}
			switch name {
			case "r":
				if inRun {
					flushRun()
					inRun = false
				}
			case "p":
				if inParagraph && !(inTable && inCell) {
					inParagraph = false
					var combined strings.Builder
					for _, run := range pRuns {
						combined.WriteString(run.Text)
					}
					text := strings.TrimSpace(combined.String())
					if text != "" {
						if len(blocks) >= maxWordPreviewBlocks {
							truncated = true
							continue
						}
						paragraphCount++
						blkType, level := classifyWordStyle(pStyle, pIsList)
						blocks = append(blocks, OfficeDocBlock{
							Type:  blkType,
							Level: level,
							Text:  combined.String(),
							Runs:  pRuns,
						})
					}
				}
			case "tc":
				if inTable && inCell {
					currentTableRow = append(currentTableRow, strings.TrimSpace(cellTextBuf.String()))
					inCell = false
				}
			case "tr":
				if inTable && len(currentTableRow) > 0 {
					currentTableRows = append(currentTableRows, currentTableRow)
					currentTableRow = nil
				}
			case "tbl":
				if inTable {
					inTable = false
					if len(currentTableRows) > 0 {
						if len(blocks) >= maxWordPreviewBlocks {
							truncated = true
						} else {
							blocks = append(blocks, OfficeDocBlock{
								Type: "table",
								Rows: currentTableRows,
							})
						}
					}
					currentTableRows = nil
				}
			}
		}
	}

	notice := ""
	if truncated {
		notice = fmt.Sprintf("文档内容较长，仅展示前 %d 个内容块，完整文档请下载到本地查看", maxWordPreviewBlocks)
	}
	return &OfficePreviewResult{
		Kind:        "word",
		FormatLabel: "Word 文档 (.docx)",
		Blocks:      blocks,
		Paragraphs:  paragraphCount,
		Truncated:   truncated,
		Notice:      notice,
	}, nil
}

func classifyWordStyle(style string, isList bool) (string, int) {
	lower := strings.ToLower(strings.TrimSpace(style))
	switch {
	case lower == "title":
		return "heading", 1
	case lower == "subtitle":
		return "heading", 2
	case strings.HasPrefix(lower, "heading"):
		lvlStr := strings.TrimSpace(strings.TrimPrefix(lower, "heading"))
		if lvl, err := strconv.Atoi(lvlStr); err == nil && lvl >= 1 && lvl <= 6 {
			return "heading", lvl
		}
		return "heading", 2
	case isList || strings.Contains(lower, "list"):
		return "list_item", 0
	default:
		return "paragraph", 0
	}
}

func hasFalseVal(attrs []xml.Attr) bool {
	val := strings.TrimSpace(getAttr(attrs, "val"))
	return val == "0" || strings.EqualFold(val, "false")
}

func getAttr(attrs []xml.Attr, local string) string {
	for _, a := range attrs {
		if a.Name.Local == local {
			return a.Value
		}
	}
	return ""
}

// ---------- XLSX 解析 ----------

type xlsxWorkbookMeta struct {
	Sheets []struct {
		Name string `xml:"name,attr"`
		RID  string `xml:"id,attr"`
	} `xml:"sheets>sheet"`
}

type xlsxRelMeta struct {
	Relationships []struct {
		ID     string `xml:"Id,attr"`
		Target string `xml:"Target,attr"`
	} `xml:"Relationship"`
}

func parseXlsxFromZip(files map[string]*zip.File) (*OfficePreviewResult, error) {
	// 1. 共享字符串表
	var sharedStrings []string
	if ssf, ok := files["xl/sharedStrings.xml"]; ok {
		if rawSS, err := readZipFileLimited(ssf); err == nil {
			sharedStrings = parseXlsxSharedStrings(rawSS)
		}
	}

	// 2. 关系表映射 rId -> sheet path
	relsMap := make(map[string]string)
	if rf, ok := files["xl/_rels/workbook.xml.rels"]; ok {
		if rawRel, err := readZipFileLimited(rf); err == nil {
			var relMeta xlsxRelMeta
			if xml.Unmarshal(rawRel, &relMeta) == nil {
				for _, rel := range relMeta.Relationships {
					target := strings.ReplaceAll(strings.TrimSpace(rel.Target), "\\", "/")
					target = strings.TrimPrefix(target, "/")
					if !strings.HasPrefix(target, "xl/") {
						target = "xl/" + target
					}
					relsMap[rel.ID] = target
				}
			}
		}
	}

	// 3. 解析 workbook 中的 sheet 列表
	type sheetEntry struct {
		name string
		path string
	}
	var ordered []sheetEntry
	if wf, ok := files["xl/workbook.xml"]; ok {
		if rawWB, err := readZipFileLimited(wf); err == nil {
			var wb xlsxWorkbookMeta
			if xml.Unmarshal(rawWB, &wb) == nil {
				for idx, sh := range wb.Sheets {
					p := relsMap[sh.RID]
					if p == "" {
						p = fmt.Sprintf("xl/worksheets/sheet%d.xml", idx+1)
					}
					ordered = append(ordered, sheetEntry{name: sh.Name, path: p})
				}
			}
		}
	}

	if len(ordered) == 0 {
		for name := range files {
			if strings.HasPrefix(name, "xl/worksheets/") && strings.HasSuffix(name, ".xml") {
				ordered = append(ordered, sheetEntry{name: strings.TrimSuffix(path.Base(name), ".xml"), path: name})
			}
		}
	}

	var sheets []OfficeSheet
	anyTruncated := false
	for idx, entry := range ordered {
		if idx >= maxExcelPreviewSheets {
			anyTruncated = true
			break
		}
		zf, ok := files[entry.path]
		if !ok {
			continue
		}
		rawSheet, err := readZipFileLimited(zf)
		if err != nil {
			continue
		}
		sh := parseXlsxWorksheetXML(entry.name, rawSheet, sharedStrings)
		if sh.Truncated {
			anyTruncated = true
		}
		sheets = append(sheets, sh)
	}

	if len(sheets) == 0 {
		return nil, errors.New("未能从 .xlsx 中读取到有效工作表数据")
	}
	notice := ""
	if anyTruncated {
		notice = fmt.Sprintf("表格数据较大，预览已限制最多 %d 个工作表 / 每表 %d 行 × %d 列", maxExcelPreviewSheets, maxExcelPreviewRows, maxExcelPreviewCols)
	}
	return &OfficePreviewResult{
		Kind:        "excel",
		FormatLabel: "Excel 工作簿 (.xlsx)",
		Sheets:      sheets,
		Truncated:   anyTruncated,
		Notice:      notice,
	}, nil
}

func parseXlsxSharedStrings(raw []byte) []string {
	dec := xml.NewDecoder(bytes.NewReader(raw))
	var out []string
	var inSI bool
	var buf strings.Builder

	for {
		tok, err := dec.Token()
		if err != nil {
			break
		}
		switch el := tok.(type) {
		case xml.StartElement:
			switch el.Name.Local {
			case "si":
				inSI = true
				buf.Reset()
			case "t":
				if inSI {
					var s string
					if dec.DecodeElement(&s, &el) == nil {
						buf.WriteString(s)
					}
				}
			}
		case xml.EndElement:
			if el.Name.Local == "si" && inSI {
				out = append(out, buf.String())
				inSI = false
			}
		}
	}
	return out
}

func colLettersToIndex(letters string) int {
	res := 0
	for _, ch := range strings.ToUpper(letters) {
		if ch < 'A' || ch > 'Z' {
			return -1
		}
		res = res*26 + int(ch-'A'+1)
	}
	return res - 1
}

func parseXlsxWorksheetXML(sheetName string, raw []byte, sharedStrings []string) OfficeSheet {
	dec := xml.NewDecoder(bytes.NewReader(raw))
	var rows [][]string
	maxColCount := 0
	totalRows := 0
	totalCols := 0
	truncated := false

	inSheetData := false
	var currentRow []string
	var inRow bool
	var curRowNum int
	var inCell bool
	var cellType string
	var cellColIdx int
	var cellVal strings.Builder
	var cellInline strings.Builder

	for {
		tok, err := dec.Token()
		if err != nil {
			break
		}
		switch el := tok.(type) {
		case xml.StartElement:
			switch el.Name.Local {
			case "sheetData":
				inSheetData = true
			case "row":
				if !inSheetData {
					continue
				}
				totalRows++
				if len(rows) >= maxExcelPreviewRows {
					truncated = true
					continue
				}
				inRow = true
				currentRow = nil
				curRowNum++
				if rAttr := getAttr(el.Attr, "r"); rAttr != "" {
					if rNum, err := strconv.Atoi(rAttr); err == nil && rNum > 0 {
						// 如果中间存在少量空行（不超过 20 行间隔），保留可视化空行，超大跳跃避免内存膨胀
						if rNum > curRowNum && rNum-curRowNum <= 20 {
							for curRowNum < rNum && len(rows) < maxExcelPreviewRows {
								rows = append(rows, []string{})
								curRowNum++
							}
						} else {
							curRowNum = rNum
						}
					}
				}
			case "c":
				if !inRow {
					continue
				}
				inCell = true
				cellType = getAttr(el.Attr, "t")
				cellColIdx = len(currentRow)
				if ref := getAttr(el.Attr, "r"); ref != "" {
					if m := cellCoordRe.FindStringSubmatch(ref); len(m) == 3 {
						if idx := colLettersToIndex(m[1]); idx >= 0 {
							cellColIdx = idx
						}
					}
				}
				cellVal.Reset()
				cellInline.Reset()
			case "v":
				if inCell {
					var s string
					if dec.DecodeElement(&s, &el) == nil {
						cellVal.WriteString(s)
					}
				}
			case "t":
				if inCell && cellType == "inlineStr" {
					var s string
					if dec.DecodeElement(&s, &el) == nil {
						cellInline.WriteString(s)
					}
				}
			}

		case xml.EndElement:
			switch el.Name.Local {
			case "sheetData":
				inSheetData = false
			case "c":
				if !inCell {
					continue
				}
				inCell = false
				if cellColIdx+1 > totalCols {
					totalCols = cellColIdx + 1
				}
				if cellColIdx >= maxExcelPreviewCols {
					truncated = true
					continue
				}
				val := ""
				switch cellType {
				case "s":
					if idx, err := strconv.Atoi(strings.TrimSpace(cellVal.String())); err == nil && idx >= 0 && idx < len(sharedStrings) {
						val = sharedStrings[idx]
					}
				case "inlineStr":
					val = cellInline.String()
				case "b":
					if strings.TrimSpace(cellVal.String()) == "1" {
						val = "TRUE"
					} else {
						val = "FALSE"
					}
				default:
					val = cellVal.String()
				}
				for len(currentRow) <= cellColIdx {
					currentRow = append(currentRow, "")
				}
				currentRow[cellColIdx] = val
				if len(currentRow) > maxColCount {
					maxColCount = len(currentRow)
				}
			case "row":
				if inRow {
					rows = append(rows, currentRow)
					inRow = false
				}
			}
		}
	}

	for i := range rows {
		for len(rows[i]) < maxColCount {
			rows[i] = append(rows[i], "")
		}
	}

	return OfficeSheet{
		Name:      sheetName,
		Rows:      rows,
		TotalRows: totalRows,
		TotalCols: maxInt(totalCols, maxColCount),
		Truncated: truncated,
	}
}

// ---------- SpreadsheetML 2003 XML & HTML 表格 ----------

func parseSpreadsheetMLPreview(raw []byte) (*OfficePreviewResult, error) {
	dec := xml.NewDecoder(bytes.NewReader(raw))
	var sheets []OfficeSheet
	var curSheet *OfficeSheet
	var curRow []string
	inTable := false
	inRow := false
	inCell := false
	colIdx := 0
	var dataBuf strings.Builder
	truncated := false

	for {
		tok, err := dec.Token()
		if err != nil {
			break
		}
		switch el := tok.(type) {
		case xml.StartElement:
			switch el.Name.Local {
			case "Worksheet":
				if len(sheets) >= maxExcelPreviewSheets {
					truncated = true
					curSheet = nil
					continue
				}
				name := getAttr(el.Attr, "Name")
				if name == "" {
					name = fmt.Sprintf("Sheet%d", len(sheets)+1)
				}
				curSheet = &OfficeSheet{Name: name}
			case "Table":
				if curSheet != nil {
					inTable = true
				}
			case "Row":
				if inTable && curSheet != nil {
					curSheet.TotalRows++
					if len(curSheet.Rows) >= maxExcelPreviewRows {
						truncated = true
						curSheet.Truncated = true
						continue
					}
					inRow = true
					curRow = nil
					colIdx = 0
				}
			case "Cell":
				if inRow {
					inCell = true
					if idxStr := getAttr(el.Attr, "Index"); idxStr != "" {
						if idx, err := strconv.Atoi(idxStr); err == nil && idx > 0 {
							colIdx = idx - 1
						}
					}
					dataBuf.Reset()
				}
			case "Data":
				if inCell {
					var s string
					if dec.DecodeElement(&s, &el) == nil {
						dataBuf.WriteString(s)
					}
				}
			}
		case xml.EndElement:
			switch el.Name.Local {
			case "Cell":
				if inCell && curSheet != nil {
					inCell = false
					if colIdx+1 > curSheet.TotalCols {
						curSheet.TotalCols = colIdx + 1
					}
					if colIdx < maxExcelPreviewCols {
						for len(curRow) <= colIdx {
							curRow = append(curRow, "")
						}
						curRow[colIdx] = dataBuf.String()
					} else {
						curSheet.Truncated = true
						truncated = true
					}
					colIdx++
				}
			case "Row":
				if inRow && curSheet != nil {
					curSheet.Rows = append(curSheet.Rows, curRow)
					inRow = false
				}
			case "Table":
				inTable = false
			case "Worksheet":
				if curSheet != nil {
					maxC := 0
					for _, r := range curSheet.Rows {
						if len(r) > maxC {
							maxC = len(r)
						}
					}
					for i := range curSheet.Rows {
						for len(curSheet.Rows[i]) < maxC {
							curSheet.Rows[i] = append(curSheet.Rows[i], "")
						}
					}
					sheets = append(sheets, *curSheet)
					curSheet = nil
				}
			}
		}
	}

	if len(sheets) == 0 {
		return nil, errors.New("未解析到 SpreadsheetML 工作表数据")
	}
	return &OfficePreviewResult{
		Kind:        "excel",
		FormatLabel: "Excel XML 工作簿",
		Sheets:      sheets,
		Truncated:   truncated,
	}, nil
}

// ---------- OLE2 CFBF 容器 & BIFF8 .xls 解析 ----------

func parseOLE2Office(fileName, ext string, data []byte) (*OfficePreviewResult, error) {
	streams, err := readOLE2Streams(data)
	if err != nil {
		if ext == ".doc" {
			return extractLegacyDocPreview(fileName, data)
		}
		return nil, fmt.Errorf("解析旧版 Office 容器失败: %w", err)
	}

	if wbData, ok := streams["Workbook"]; ok {
		return parseBIFF8Workbook(wbData)
	}
	if wbData, ok := streams["Book"]; ok {
		return parseBIFF8Workbook(wbData)
	}
	if _, ok := streams["WordDocument"]; ok || ext == ".doc" {
		return extractLegacyDocPreview(fileName, data)
	}
	return nil, fmt.Errorf("无法识别该 OLE2 Office 文件 (%s)，请下载到本地查看", fileName)
}

type ole2DirEntry struct {
	name        string
	objType     byte
	startSector uint32
	streamSize  uint64
}

func readOLE2Streams(data []byte) (map[string][]byte, error) {
	if len(data) < 512 {
		return nil, errors.New("OLE2 文件头不完整")
	}
	sectorShift := binary.LittleEndian.Uint16(data[30:32])
	miniSectorShift := binary.LittleEndian.Uint16(data[32:34])
	if sectorShift < 9 || sectorShift > 12 || miniSectorShift < 6 || miniSectorShift >= sectorShift {
		return nil, errors.New("无效的 OLE2 扇区尺寸")
	}
	sectorSize := 1 << sectorShift
	miniSectorSize := 1 << miniSectorShift
	firstDirSector := binary.LittleEndian.Uint32(data[48:52])
	miniCutoff := binary.LittleEndian.Uint32(data[56:60])
	firstMiniFAT := binary.LittleEndian.Uint32(data[60:64])
	firstDIFAT := binary.LittleEndian.Uint32(data[68:72])
	numDIFAT := binary.LittleEndian.Uint32(data[72:76])

	readSector := func(sec uint32) ([]byte, error) {
		off := int64(sec+1) * int64(sectorSize)
		if off < 512 || off+int64(sectorSize) > int64(len(data)) {
			return nil, fmt.Errorf("扇区越界: %d", sec)
		}
		return data[off : off+int64(sectorSize)], nil
	}

	// 1. 收集所有 FAT 扇区号
	var fatSectors []uint32
	for i := 0; i < 109; i++ {
		off := 76 + i*4
		sec := binary.LittleEndian.Uint32(data[off : off+4])
		if sec != ole2FreeSect && sec != ole2EndOfChain {
			fatSectors = append(fatSectors, sec)
		}
	}
	difatSec := firstDIFAT
	for step := uint32(0); step < numDIFAT && difatSec != ole2FreeSect && difatSec != ole2EndOfChain; step++ {
		secData, err := readSector(difatSec)
		if err != nil {
			break
		}
		entriesPerSec := sectorSize/4 - 1
		for i := 0; i < entriesPerSec; i++ {
			s := binary.LittleEndian.Uint32(secData[i*4 : (i+1)*4])
			if s != ole2FreeSect && s != ole2EndOfChain {
				fatSectors = append(fatSectors, s)
			}
		}
		difatSec = binary.LittleEndian.Uint32(secData[sectorSize-4 : sectorSize])
	}

	// 2. 构建 FAT 表
	var fat []uint32
	for _, sec := range fatSectors {
		secData, err := readSector(sec)
		if err != nil {
			continue
		}
		for i := 0; i+4 <= len(secData); i += 4 {
			fat = append(fat, binary.LittleEndian.Uint32(secData[i:i+4]))
		}
	}
	if len(fat) == 0 {
		return nil, errors.New("OLE2 FAT 表为空")
	}

	readChain := func(start uint32, maxBytes uint64) ([]byte, error) {
		var out bytes.Buffer
		cur := start
		seen := make(map[uint32]bool)
		for steps := 0; steps < ole2MaxChainSteps && cur != ole2EndOfChain && cur != ole2FreeSect; steps++ {
			if seen[cur] {
				return nil, errors.New("OLE2 扇区链存在循环引用")
			}
			seen[cur] = true
			secData, err := readSector(cur)
			if err != nil {
				break
			}
			out.Write(secData)
			if maxBytes > 0 && uint64(out.Len()) >= maxBytes {
				break
			}
			if int(cur) >= len(fat) {
				break
			}
			cur = fat[cur]
		}
		b := out.Bytes()
		if maxBytes > 0 && uint64(len(b)) > maxBytes {
			b = b[:maxBytes]
		}
		return b, nil
	}

	// 3. 解析根目录扇区链
	dirBytes, err := readChain(firstDirSector, maxOfficePreviewBytes)
	if err != nil {
		return nil, err
	}
	var entries []ole2DirEntry
	for off := 0; off+128 <= len(dirBytes); off += 128 {
		item := dirBytes[off : off+128]
		nameLen := binary.LittleEndian.Uint16(item[64:66])
		if nameLen > 64 {
			nameLen = 64
		}
		name := ""
		if nameLen >= 2 {
			u16Count := int(nameLen-2) / 2
			u16s := make([]uint16, u16Count)
			for i := 0; i < u16Count; i++ {
				u16s[i] = binary.LittleEndian.Uint16(item[i*2 : i*2+2])
			}
			name = string(utf16.Decode(u16s))
		}
		objType := item[66]
		startSec := binary.LittleEndian.Uint32(item[116:120])
		streamSz := uint64(binary.LittleEndian.Uint32(item[120:124]))
		if sectorSize == 4096 {
			streamSz = binary.LittleEndian.Uint64(item[120:128])
		}
		entries = append(entries, ole2DirEntry{
			name:        name,
			objType:     objType,
			startSector: startSec,
			streamSize:  streamSz,
		})
	}

	// 4. 构建 MiniFAT & MiniStream 容器（若存在）
	var miniFAT []uint32
	var miniStream []byte
	if firstMiniFAT != ole2FreeSect && firstMiniFAT != ole2EndOfChain && len(entries) > 0 && entries[0].objType == 5 {
		if mfBytes, err := readChain(firstMiniFAT, maxOfficePreviewBytes); err == nil {
			for i := 0; i+4 <= len(mfBytes); i += 4 {
				miniFAT = append(miniFAT, binary.LittleEndian.Uint32(mfBytes[i:i+4]))
			}
		}
		if entries[0].startSector != ole2EndOfChain && entries[0].startSector != ole2FreeSect {
			miniStream, _ = readChain(entries[0].startSector, entries[0].streamSize)
		}
	}

	readMiniChain := func(start uint32, maxBytes uint64) []byte {
		var out bytes.Buffer
		cur := start
		seen := make(map[uint32]bool)
		for steps := 0; steps < ole2MaxChainSteps && cur != ole2EndOfChain && cur != ole2FreeSect; steps++ {
			if seen[cur] {
				break
			}
			seen[cur] = true
			off := int(cur) * miniSectorSize
			if off < 0 || off+miniSectorSize > len(miniStream) {
				break
			}
			out.Write(miniStream[off : off+miniSectorSize])
			if uint64(out.Len()) >= maxBytes || int(cur) >= len(miniFAT) {
				break
			}
			cur = miniFAT[cur]
		}
		b := out.Bytes()
		if uint64(len(b)) > maxBytes {
			b = b[:maxBytes]
		}
		return b
	}

	result := make(map[string][]byte)
	for _, entry := range entries {
		if entry.objType != 2 || entry.name == "" || entry.streamSize == 0 || entry.streamSize > maxOfficePreviewBytes {
			continue
		}
		switch entry.name {
		case "Workbook", "Book", "WordDocument":
			if entry.streamSize < uint64(miniCutoff) && len(miniStream) > 0 {
				result[entry.name] = readMiniChain(entry.startSector, entry.streamSize)
			} else {
				if streamData, err := readChain(entry.startSector, entry.streamSize); err == nil {
					result[entry.name] = streamData
				}
			}
		}
	}
	return result, nil
}

type biffRecord struct {
	id   uint16
	data []byte
}

func readBIFFRecords(stream []byte) []biffRecord {
	var recs []biffRecord
	for off := 0; off+4 <= len(stream); {
		recID := binary.LittleEndian.Uint16(stream[off : off+2])
		recLen := int(binary.LittleEndian.Uint16(stream[off+2 : off+4]))
		off += 4
		if off+recLen > len(stream) {
			break
		}
		recs = append(recs, biffRecord{
			id:   recID,
			data: stream[off : off+recLen],
		})
		off += recLen
	}
	return recs
}

func parseBIFF8Workbook(stream []byte) (*OfficePreviewResult, error) {
	recs := readBIFFRecords(stream)
	if len(recs) == 0 {
		return nil, errors.New("无效的 .xls Workbook 流")
	}

	type sheetMeta struct {
		offset uint32
		name   string
	}
	var sheetMetas []sheetMeta
	var sst []string
	var date1904 bool

	for i := 0; i < len(recs); i++ {
		rec := recs[i]
		switch rec.id {
		case biffRecFilePass:
			return nil, errors.New("该 .xls 工作簿受密码加密保护，无法在线解析预览，请下载到本地打开")
		case biffRecDate1904:
			if len(rec.data) >= 2 && binary.LittleEndian.Uint16(rec.data[:2]) != 0 {
				date1904 = true
			}
		case biffRecBoundsheet:
			if len(rec.data) >= 8 {
				offset := binary.LittleEndian.Uint32(rec.data[:4])
				name, _ := decodeBIFFShortString(rec.data[6:], true)
				if name == "" {
					name = fmt.Sprintf("Sheet%d", len(sheetMetas)+1)
				}
				sheetMetas = append(sheetMetas, sheetMeta{offset: offset, name: name})
			}
		case biffRecSST:
			// 合并紧随其后的 CONTINUE 记录，防止大字符串表截断
			chunks := [][]byte{rec.data}
			for i+1 < len(recs) && recs[i+1].id == biffRecContinue {
				i++
				chunks = append(chunks, recs[i].data)
			}
			sst = decodeBIFF8SST(chunks)
		}
	}
	_ = date1904

	if len(sheetMetas) == 0 {
		// 退回按单个默认表扫描
		sheetMetas = []sheetMeta{{offset: 0, name: "Sheet1"}}
	}

	var sheets []OfficeSheet
	anyTruncated := false
	for idx, meta := range sheetMetas {
		if idx >= maxExcelPreviewSheets {
			anyTruncated = true
			break
		}
		if int(meta.offset) >= len(stream) {
			continue
		}
		sheetRecs := readBIFFRecords(stream[meta.offset:])
		sh := parseBIFFSheetRecords(meta.name, sheetRecs, sst)
		if sh.Truncated {
			anyTruncated = true
		}
		sheets = append(sheets, sh)
	}

	if len(sheets) == 0 {
		return nil, errors.New("未能从 .xls 提取出工作表内容，可能为过旧格式或仅含图表，请下载到本地查看")
	}

	return &OfficePreviewResult{
		Kind:        "excel",
		FormatLabel: "Excel 工作簿 (.xls)",
		Sheets:      sheets,
		Truncated:   anyTruncated,
	}, nil
}

func parseBIFFSheetRecords(name string, recs []biffRecord, sst []string) OfficeSheet {
	grid := make(map[int]map[int]string)
	maxRow := -1
	maxCol := -1
	truncated := false
	pendingFormulaCell := [2]int{-1, -1}

	setCell := func(r, c int, v string) {
		if r >= maxExcelPreviewRows || c >= maxExcelPreviewCols {
			truncated = true
			return
		}
		if grid[r] == nil {
			grid[r] = make(map[int]string)
		}
		grid[r][c] = v
		if r > maxRow {
			maxRow = r
		}
		if c > maxCol {
			maxCol = c
		}
	}

	inSheet := false
	for idx, rec := range recs {
		if rec.id == biffRecBOF5 {
			if inSheet {
				break
			}
			inSheet = true
			continue
		}
		if rec.id == biffRecEOF && inSheet {
			break
		}
		if idx > 0 && !inSheet {
			// 如果从 offset 0 开始扫描且前面已有数据，也继续读完首张表
		}

		switch rec.id {
		case biffRecLabelSST:
			if len(rec.data) >= 10 {
				r := int(binary.LittleEndian.Uint16(rec.data[0:2]))
				c := int(binary.LittleEndian.Uint16(rec.data[2:4]))
				sstIdx := int(binary.LittleEndian.Uint32(rec.data[6:10]))
				if sstIdx >= 0 && sstIdx < len(sst) {
					setCell(r, c, sst[sstIdx])
				}
			}
		case biffRecLabel:
			if len(rec.data) >= 8 {
				r := int(binary.LittleEndian.Uint16(rec.data[0:2]))
				c := int(binary.LittleEndian.Uint16(rec.data[2:4]))
				txt, _ := decodeBIFFUnicodeString(rec.data[6:], true)
				if txt == "" && len(rec.data) > 8 {
					txt = string(rec.data[8:])
				}
				setCell(r, c, txt)
			}
		case biffRecNumber:
			if len(rec.data) >= 14 {
				r := int(binary.LittleEndian.Uint16(rec.data[0:2]))
				c := int(binary.LittleEndian.Uint16(rec.data[2:4]))
				bits := binary.LittleEndian.Uint64(rec.data[6:14])
				setCell(r, c, formatExcelFloat(math.Float64frombits(bits)))
			}
		case biffRecRK:
			if len(rec.data) >= 10 {
				r := int(binary.LittleEndian.Uint16(rec.data[0:2]))
				c := int(binary.LittleEndian.Uint16(rec.data[2:4]))
				rk := binary.LittleEndian.Uint32(rec.data[6:10])
				setCell(r, c, formatExcelFloat(decodeBIFFRK(rk)))
			}
		case biffRecMulRK:
			if len(rec.data) >= 6 {
				r := int(binary.LittleEndian.Uint16(rec.data[0:2]))
				colFirst := int(binary.LittleEndian.Uint16(rec.data[2:4]))
				off := 4
				for col := colFirst; off+6 <= len(rec.data)-2; col++ {
					rk := binary.LittleEndian.Uint32(rec.data[off+2 : off+6])
					setCell(r, col, formatExcelFloat(decodeBIFFRK(rk)))
					off += 6
				}
			}
		case biffRecBoolErr:
			if len(rec.data) >= 8 {
				r := int(binary.LittleEndian.Uint16(rec.data[0:2]))
				c := int(binary.LittleEndian.Uint16(rec.data[2:4]))
				if rec.data[7] == 0 {
					if rec.data[6] == 0 {
						setCell(r, c, "FALSE")
					} else {
						setCell(r, c, "TRUE")
					}
				}
			}
		case biffRecFormula:
			if len(rec.data) >= 14 {
				r := int(binary.LittleEndian.Uint16(rec.data[0:2]))
				c := int(binary.LittleEndian.Uint16(rec.data[2:4]))
				// 特殊缓存结果标记 (bytes 12..13 == 0xFFFF 表示字符串/布尔/错误等非数值缓存)
				if rec.data[12] == 0xFF && rec.data[13] == 0xFF {
					if rec.data[6] == 0 {
						pendingFormulaCell = [2]int{r, c}
					} else if rec.data[6] == 1 {
						if rec.data[8] == 0 {
							setCell(r, c, "FALSE")
						} else {
							setCell(r, c, "TRUE")
						}
					}
				} else {
					bits := binary.LittleEndian.Uint64(rec.data[6:14])
					setCell(r, c, formatExcelFloat(math.Float64frombits(bits)))
				}
			}
		case biffRecString:
			if pendingFormulaCell[0] >= 0 {
				if txt, _ := decodeBIFFUnicodeString(rec.data, true); txt != "" {
					setCell(pendingFormulaCell[0], pendingFormulaCell[1], txt)
				}
				pendingFormulaCell = [2]int{-1, -1}
			}
		}
		if rec.id != biffRecFormula {
			pendingFormulaCell = [2]int{-1, -1}
		}
	}

	rowCount := maxRow + 1
	colCount := maxCol + 1
	if rowCount < 0 {
		rowCount = 0
	}
	if colCount < 0 {
		colCount = 0
	}
	rows := make([][]string, rowCount)
	for r := 0; r < rowCount; r++ {
		line := make([]string, colCount)
		if rowMap := grid[r]; rowMap != nil {
			for c, v := range rowMap {
				if c < colCount {
					line[c] = v
				}
			}
		}
		rows[r] = line
	}

	return OfficeSheet{
		Name:      name,
		Rows:      rows,
		TotalRows: rowCount,
		TotalCols: colCount,
		Truncated: truncated,
	}
}

func decodeBIFFRK(rk uint32) float64 {
	var val float64
	if rk&0x02 != 0 {
		// 有符号 30 位整数
		val = float64(int32(rk) >> 2)
	} else {
		// 截取 IEEE 754 float64 高 30 位
		bits := uint64(rk&0xFFFFFFFC) << 32
		val = math.Float64frombits(bits)
	}
	if rk&0x01 != 0 {
		val /= 100.0
	}
	return val
}

func formatExcelFloat(f float64) string {
	if math.IsNaN(f) || math.IsInf(f, 0) {
		return ""
	}
	return strconv.FormatFloat(f, 'f', -1, 64)
}

func decodeBIFFShortString(b []byte, isBIFF8 bool) (string, int) {
	if len(b) < 2 {
		return "", 0
	}
	cch := int(b[0])
	if !isBIFF8 {
		end := minInt(1+cch, len(b))
		return string(b[1:end]), end
	}
	flags := b[1]
	isUTF16 := flags&0x01 != 0
	off := 2
	var str string
	if isUTF16 {
		need := cch * 2
		if off+need > len(b) {
			need = ((len(b) - off) / 2) * 2
		}
		str = decodeUTF16LE(b[off : off+need])
		off += need
	} else {
		need := minInt(cch, len(b)-off)
		str = decodeLatin1(b[off : off+need])
		off += need
	}
	return str, off
}

func decodeBIFFUnicodeString(b []byte, hasLen bool) (string, int) {
	if len(b) < 3 {
		return "", 0
	}
	cch := int(binary.LittleEndian.Uint16(b[0:2]))
	flags := b[2]
	off := 3
	cRun := 0
	cbExt := 0
	if flags&0x08 != 0 && off+2 <= len(b) {
		cRun = int(binary.LittleEndian.Uint16(b[off : off+2]))
		off += 2
	}
	if flags&0x04 != 0 && off+4 <= len(b) {
		cbExt = int(binary.LittleEndian.Uint32(b[off : off+4]))
		off += 4
	}
	_ = hasLen
	var s string
	if flags&0x01 != 0 {
		need := minInt(cch*2, ((len(b)-off)/2)*2)
		s = decodeUTF16LE(b[off : off+need])
		off += need
	} else {
		need := minInt(cch, len(b)-off)
		s = decodeLatin1(b[off : off+need])
		off += need
	}
	off += cRun*4 + cbExt
	return s, off
}

// sstReader 处理 BIFF8 SST 跨 CONTINUE 扇区拆分问题
type sstReader struct {
	chunks [][]byte
	ci     int
	pos    int
}

func (sr *sstReader) readBytes(n int) ([]byte, bool) {
	out := make([]byte, 0, n)
	for len(out) < n {
		for sr.ci < len(sr.chunks) && sr.pos >= len(sr.chunks[sr.ci]) {
			sr.ci++
			sr.pos = 0
		}
		if sr.ci >= len(sr.chunks) {
			return out, false
		}
		rem := len(sr.chunks[sr.ci]) - sr.pos
		take := minInt(n-len(out), rem)
		out = append(out, sr.chunks[sr.ci][sr.pos:sr.pos+take]...)
		sr.pos += take
	}
	return out, true
}

func (sr *sstReader) readByte() (byte, bool) {
	b, ok := sr.readBytes(1)
	if !ok {
		return 0, false
	}
	return b[0], true
}

func (sr *sstReader) readUint16() (uint16, bool) {
	b, ok := sr.readBytes(2)
	if !ok {
		return 0, false
	}
	return binary.LittleEndian.Uint16(b), true
}

func (sr *sstReader) readUint32() (uint32, bool) {
	b, ok := sr.readBytes(4)
	if !ok {
		return 0, false
	}
	return binary.LittleEndian.Uint32(b), true
}

func (sr *sstReader) skip(n int) {
	for n > 0 {
		for sr.ci < len(sr.chunks) && sr.pos >= len(sr.chunks[sr.ci]) {
			sr.ci++
			sr.pos = 0
		}
		if sr.ci >= len(sr.chunks) {
			return
		}
		rem := len(sr.chunks[sr.ci]) - sr.pos
		step := minInt(n, rem)
		sr.pos += step
		n -= step
	}
}

func (sr *sstReader) readChars(cch int, isUTF16 bool) string {
	var chars strings.Builder
	remaining := cch
	for remaining > 0 {
		for sr.ci < len(sr.chunks) && sr.pos >= len(sr.chunks[sr.ci]) {
			sr.ci++
			sr.pos = 0
			if sr.ci >= len(sr.chunks) {
				return chars.String()
			}
			// 进入新的 CONTINUE 块时首字节指示该分片的压缩编码标志
			flag := sr.chunks[sr.ci][0]
			sr.pos = 1
			isUTF16 = flag&0x01 != 0
		}
		if sr.ci >= len(sr.chunks) {
			break
		}
		remBytes := len(sr.chunks[sr.ci]) - sr.pos
		if isUTF16 {
			canChars := remBytes / 2
			if canChars == 0 {
				sr.pos = len(sr.chunks[sr.ci])
				continue
			}
			take := minInt(remaining, canChars)
			chars.WriteString(decodeUTF16LE(sr.chunks[sr.ci][sr.pos : sr.pos+take*2]))
			sr.pos += take * 2
			remaining -= take
		} else {
			take := minInt(remaining, remBytes)
			chars.WriteString(decodeLatin1(sr.chunks[sr.ci][sr.pos : sr.pos+take]))
			sr.pos += take
			remaining -= take
		}
	}
	return chars.String()
}

func decodeBIFF8SST(chunks [][]byte) []string {
	sr := &sstReader{chunks: chunks}
	if _, ok := sr.readUint32(); !ok { // cstTotal
		return nil
	}
	uniqueCount, ok := sr.readUint32()
	if !ok || uniqueCount > 200000 {
		return nil
	}

	out := make([]string, 0, minInt(int(uniqueCount), 4096))
	for i := uint32(0); i < uniqueCount; i++ {
		cch, ok := sr.readUint16()
		if !ok {
			break
		}
		flags, ok := sr.readByte()
		if !ok {
			break
		}
		var cRun uint16
		var cbExt uint32
		if flags&0x08 != 0 {
			cRun, _ = sr.readUint16()
		}
		if flags&0x04 != 0 {
			cbExt, _ = sr.readUint32()
		}
		out = append(out, sr.readChars(int(cch), flags&0x01 != 0))
		sr.skip(int(cRun)*4 + int(cbExt))
	}
	return out
}

func decodeUTF16LE(b []byte) string {
	n := len(b) / 2
	u := make([]uint16, n)
	for i := 0; i < n; i++ {
		u[i] = binary.LittleEndian.Uint16(b[i*2 : i*2+2])
	}
	return string(utf16.Decode(u))
}

func decodeLatin1(b []byte) string {
	runes := make([]rune, len(b))
	for i, v := range b {
		runes[i] = rune(v)
	}
	return string(runes)
}

// ---------- HTML 文档 / HTML 表格解析 ----------

func parseHTMLTablesAsExcel(raw []byte) []OfficeSheet {
	doc, err := xhtml.Parse(bytes.NewReader(raw))
	if err != nil {
		return nil
	}
	var sheets []OfficeSheet
	var walk func(*xhtml.Node)
	walk = func(n *xhtml.Node) {
		if len(sheets) >= maxExcelPreviewSheets {
			return
		}
		if n.Type == xhtml.ElementNode && n.Data == "table" {
			var rows [][]string
			maxC := 0
			var collectRows func(*xhtml.Node)
			collectRows = func(cur *xhtml.Node) {
				if cur.Type == xhtml.ElementNode && cur.Data == "tr" {
					if len(rows) >= maxExcelPreviewRows {
						return
					}
					var row []string
					for cell := cur.FirstChild; cell != nil; cell = cell.NextSibling {
						if cell.Type == xhtml.ElementNode && (cell.Data == "td" || cell.Data == "th") {
							if len(row) < maxExcelPreviewCols {
								row = append(row, strings.TrimSpace(extractHTMLNodeText(cell)))
							}
						}
					}
					if len(row) > 0 {
						if len(row) > maxC {
							maxC = len(row)
						}
						rows = append(rows, row)
					}
					return
				}
				for ch := cur.FirstChild; ch != nil; ch = ch.NextSibling {
					collectRows(ch)
				}
			}
			collectRows(n)
			if len(rows) > 0 {
				for i := range rows {
					for len(rows[i]) < maxC {
						rows[i] = append(rows[i], "")
					}
				}
				sheets = append(sheets, OfficeSheet{
					Name:      fmt.Sprintf("Table%d", len(sheets)+1),
					Rows:      rows,
					TotalRows: len(rows),
					TotalCols: maxC,
				})
			}
			return
		}
		for ch := n.FirstChild; ch != nil; ch = ch.NextSibling {
			walk(ch)
		}
	}
	walk(doc)
	return sheets
}

func parseHTMLAsWordBlocks(label string, raw []byte) *OfficePreviewResult {
	doc, err := xhtml.Parse(bytes.NewReader(raw))
	if err != nil {
		return buildPlainParagraphPreview(label, string(raw))
	}
	var blocks []OfficeDocBlock
	paragraphCount := 0

	var walk func(*xhtml.Node)
	walk = func(n *xhtml.Node) {
		if len(blocks) >= maxWordPreviewBlocks {
			return
		}
		if n.Type == xhtml.ElementNode {
			switch n.Data {
			case "style", "script", "head":
				return
			case "h1", "h2", "h3", "h4", "h5", "h6":
				txt := strings.TrimSpace(extractHTMLNodeText(n))
				if txt != "" {
					lvl, _ := strconv.Atoi(n.Data[1:])
					paragraphCount++
					blocks = append(blocks, OfficeDocBlock{
						Type:  "heading",
						Level: lvl,
						Text:  txt,
						Runs:  []OfficeTextRun{{Text: txt, Bold: true}},
					})
				}
				return
			case "li":
				txt := strings.TrimSpace(extractHTMLNodeText(n))
				if txt != "" {
					paragraphCount++
					blocks = append(blocks, OfficeDocBlock{
						Type: "list_item",
						Text: txt,
						Runs: []OfficeTextRun{{Text: txt}},
					})
				}
				return
			case "p":
				runs := extractHTMLInlineRuns(n, false, false, false)
				txt := strings.TrimSpace(joinRunTexts(runs))
				if txt != "" {
					paragraphCount++
					blocks = append(blocks, OfficeDocBlock{
						Type: "paragraph",
						Text: txt,
						Runs: runs,
					})
				}
				return
			case "table":
				sheets := parseHTMLTablesAsExcelNode(n)
				if len(sheets) > 0 {
					blocks = append(blocks, OfficeDocBlock{
						Type: "table",
						Rows: sheets,
					})
				}
				return
			}
		}
		for ch := n.FirstChild; ch != nil; ch = ch.NextSibling {
			walk(ch)
		}
	}
	walk(doc)

	return &OfficePreviewResult{
		Kind:        "word",
		FormatLabel: label,
		Blocks:      blocks,
		Paragraphs:  paragraphCount,
	}
}

func parseHTMLTablesAsExcelNode(tbl *xhtml.Node) [][]string {
	var rows [][]string
	var walkRows func(*xhtml.Node)
	walkRows = func(cur *xhtml.Node) {
		if cur.Type == xhtml.ElementNode && cur.Data == "tr" {
			var row []string
			for c := cur.FirstChild; c != nil; c = c.NextSibling {
				if c.Type == xhtml.ElementNode && (c.Data == "td" || c.Data == "th") {
					row = append(row, strings.TrimSpace(extractHTMLNodeText(c)))
				}
			}
			if len(row) > 0 {
				rows = append(rows, row)
			}
			return
		}
		for ch := cur.FirstChild; ch != nil; ch = ch.NextSibling {
			walkRows(ch)
		}
	}
	walkRows(tbl)
	return rows
}

func extractHTMLNodeText(n *xhtml.Node) string {
	if n.Type == xhtml.TextNode {
		return n.Data
	}
	if n.Type == xhtml.ElementNode && n.Data == "br" {
		return "\n"
	}
	var sb strings.Builder
	for ch := n.FirstChild; ch != nil; ch = ch.NextSibling {
		sb.WriteString(extractHTMLNodeText(ch))
	}
	return sb.String()
}

func extractHTMLInlineRuns(n *xhtml.Node, bold, italic, underline bool) []OfficeTextRun {
	if n.Type == xhtml.TextNode {
		if n.Data == "" {
			return nil
		}
		return []OfficeTextRun{{
			Text:      n.Data,
			Bold:      bold,
			Italic:    italic,
			Underline: underline,
		}}
	}
	b, it, u := bold, italic, underline
	if n.Type == xhtml.ElementNode {
		switch n.Data {
		case "b", "strong":
			b = true
		case "i", "em":
			it = true
		case "u":
			u = true
		case "br":
			return []OfficeTextRun{{Text: "\n"}}
		}
	}
	var out []OfficeTextRun
	for ch := n.FirstChild; ch != nil; ch = ch.NextSibling {
		out = append(out, extractHTMLInlineRuns(ch, b, it, u)...)
	}
	return out
}

func joinRunTexts(runs []OfficeTextRun) string {
	var sb strings.Builder
	for _, r := range runs {
		sb.WriteString(r.Text)
	}
	return sb.String()
}

func buildPlainParagraphPreview(label, raw string) *OfficePreviewResult {
	lines := strings.Split(strings.ReplaceAll(raw, "\r\n", "\n"), "\n")
	var blocks []OfficeDocBlock
	for _, ln := range lines {
		t := strings.TrimSpace(ln)
		if t == "" {
			continue
		}
		if len(blocks) >= maxWordPreviewBlocks {
			break
		}
		blocks = append(blocks, OfficeDocBlock{
			Type: "paragraph",
			Text: t,
			Runs: []OfficeTextRun{{Text: t}},
		})
	}
	return &OfficePreviewResult{
		Kind:        "word",
		FormatLabel: label,
		Blocks:      blocks,
		Paragraphs:  len(blocks),
	}
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}
