package storage

import (
	"archive/zip"
	"bytes"
	"encoding/binary"
	"math"
	"strings"
	"testing"
)

func buildTestZip(t *testing.T, entries map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, content := range entries {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatalf("create zip entry %s: %v", name, err)
		}
		if _, err := w.Write([]byte(content)); err != nil {
			t.Fatalf("write zip entry %s: %v", name, err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatalf("close zip: %v", err)
	}
	return buf.Bytes()
}

func TestParseOfficePreview_XLSX(t *testing.T) {
	data := buildTestZip(t, map[string]string{
		"xl/workbook.xml": `<?xml version="1.0" encoding="UTF-8"?>
<workbook xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships">
  <sheets>
    <sheet name="账单明细" sheetId="1" r:id="rId1"/>
    <sheet name="汇总" sheetId="2" r:id="rId2"/>
  </sheets>
</workbook>`,
		"xl/_rels/workbook.xml.rels": `<?xml version="1.0" encoding="UTF-8"?>
<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">
  <Relationship Id="rId1" Target="worksheets/sheet1.xml"/>
  <Relationship Id="rId2" Target="/xl/worksheets/sheet2.xml"/>
</Relationships>`,
		"xl/sharedStrings.xml": `<?xml version="1.0" encoding="UTF-8"?>
<sst xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main">
  <si><t>项目名称</t></si>
  <si><t>金额</t></si>
  <si><r><t>示例</t></r><r><t>业务</t></r></si>
</sst>`,
		"xl/worksheets/sheet1.xml": `<?xml version="1.0" encoding="UTF-8"?>
<worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main">
  <sheetData>
    <row r="1">
      <c r="A1" t="s"><v>0</v></c>
      <c r="C1" t="s"><v>1</v></c>
      <c r="D1" t="inlineStr"><is><t>状态</t></is></c>
    </row>
    <row r="2">
      <c r="A2" t="s"><v>2</v></c>
      <c r="C2"><v>1280.5</v></c>
      <c r="D2" t="b"><v>1</v></c>
    </row>
  </sheetData>
</worksheet>`,
		"xl/worksheets/sheet2.xml": `<?xml version="1.0" encoding="UTF-8"?>
<worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main">
  <sheetData>
    <row r="1"><c r="A1" t="inlineStr"><is><t>合计</t></is></c><c r="B1"><v>1</v></c></row>
  </sheetData>
</worksheet>`,
	})

	res, err := ParseOfficePreview("finance.xlsx", data)
	if err != nil {
		t.Fatalf("ParseOfficePreview xlsx failed: %v", err)
	}
	if res.Kind != "excel" || len(res.Sheets) != 2 {
		t.Fatalf("unexpected xlsx result: %+v", res)
	}
	s1 := res.Sheets[0]
	if s1.Name != "账单明细" || len(s1.Rows) != 2 {
		t.Fatalf("unexpected sheet1: %+v", s1)
	}
	if s1.Rows[0][0] != "项目名称" || s1.Rows[0][1] != "" || s1.Rows[0][2] != "金额" || s1.Rows[0][3] != "状态" {
		t.Fatalf("unexpected row0 sparse alignment: %#v", s1.Rows[0])
	}
	if s1.Rows[1][0] != "示例业务" || s1.Rows[1][2] != "1280.5" || s1.Rows[1][3] != "TRUE" {
		t.Fatalf("unexpected row1 values: %#v", s1.Rows[1])
	}
	if res.Sheets[1].Name != "汇总" || res.Sheets[1].Rows[0][0] != "合计" {
		t.Fatalf("unexpected sheet2: %+v", res.Sheets[1])
	}
}

func TestParseOfficePreview_DOCX(t *testing.T) {
	data := buildTestZip(t, map[string]string{
		"word/document.xml": `<?xml version="1.0" encoding="UTF-8"?>
<w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main">
  <w:body>
    <w:p>
      <w:pPr><w:pStyle w:val="Heading1"/></w:pPr>
      <w:r><w:t>系统巡检报告</w:t></w:r>
    </w:p>
    <w:p>
      <w:r><w:rPr><w:b/><w:color w:val="1D4ED8"/></w:rPr><w:t>重点结论：</w:t></w:r>
      <w:r><w:t>全部容器运行正常</w:t></w:r>
    </w:p>
    <w:p>
      <w:pPr><w:numPr><w:ilvl w:val="0"/><w:numId w:val="1"/></w:numPr></w:pPr>
      <w:r><w:t>检查项目一</w:t></w:r>
    </w:p>
    <w:tbl>
      <w:tr><w:tc><w:p><w:r><w:t>节点</w:t></w:r></w:p></w:tc><w:tc><w:p><w:r><w:t>状态</w:t></w:r></w:p></w:tc></w:tr>
      <w:tr><w:tc><w:p><w:r><w:t>node-1</w:t></w:r></w:p></w:tc><w:tc><w:p><w:r><w:t>OK</w:t></w:r></w:p></w:tc></w:tr>
    </w:tbl>
  </w:body>
</w:document>`,
	})

	res, err := ParseOfficePreview("report.docx", data)
	if err != nil {
		t.Fatalf("ParseOfficePreview docx failed: %v", err)
	}
	if res.Kind != "word" || len(res.Blocks) != 4 {
		t.Fatalf("unexpected docx result: %+v", res)
	}
	if res.Blocks[0].Type != "heading" || res.Blocks[0].Level != 1 || res.Blocks[0].Text != "系统巡检报告" {
		t.Fatalf("unexpected heading block: %+v", res.Blocks[0])
	}
	if len(res.Blocks[1].Runs) != 2 || !res.Blocks[1].Runs[0].Bold || res.Blocks[1].Runs[0].Color != "#1D4ED8" {
		t.Fatalf("unexpected runs in paragraph: %+v", res.Blocks[1])
	}
	if res.Blocks[2].Type != "list_item" || res.Blocks[2].Text != "检查项目一" {
		t.Fatalf("unexpected list item: %+v", res.Blocks[2])
	}
	if res.Blocks[3].Type != "table" || len(res.Blocks[3].Rows) != 2 || res.Blocks[3].Rows[1][1] != "OK" {
		t.Fatalf("unexpected table block: %+v", res.Blocks[3])
	}
}

func TestParseOfficePreview_DisguisedXLSAndBIFF8OLE2(t *testing.T) {
	// 1. HTML 表格伪装的 .xls（国内企业后端常见导出）
	htmlXls := []byte(`<html><body><table><tr><th>编号</th><th>姓名</th></tr><tr><td>1001</td><td>张三</td></tr></table></body></html>`)
	resHTML, err := ParseOfficePreview("export.xls", htmlXls)
	if err != nil {
		t.Fatalf("ParseOfficePreview HTML xls failed: %v", err)
	}
	if resHTML.Kind != "excel" || len(resHTML.Sheets) != 1 || resHTML.Sheets[0].Rows[1][1] != "张三" {
		t.Fatalf("unexpected HTML xls parse result: %+v", resHTML)
	}

	// 2. SpreadsheetML 2003 XML .xls
	xmlXls := []byte(`<?xml version="1.0"?><Workbook xmlns="urn:schemas-microsoft-com:office:spreadsheet"><Worksheet ss:Name="明细"><Table><Row><Cell><Data ss:Type="String">日期</Data></Cell><Cell><Data ss:Type="Number">42</Data></Cell></Row></Table></Worksheet></Workbook>`)
	resXML, err := ParseOfficePreview("report.xls", xmlXls)
	if err != nil {
		t.Fatalf("ParseOfficePreview SpreadsheetML xls failed: %v", err)
	}
	if resXML.Kind != "excel" || resXML.Sheets[0].Name != "明细" || resXML.Sheets[0].Rows[0][1] != "42" {
		t.Fatalf("unexpected SpreadsheetML result: %+v", resXML)
	}

	// 3. 真实最小 OLE2 + BIFF8 二进制 .xls
	biff := buildMinimalBIFF8Workbook()
	ole2 := buildMinimalOLE2WithWorkbook(biff)
	resBIFF, err := ParseOfficePreview("legacy.xls", ole2)
	if err != nil {
		t.Fatalf("ParseOfficePreview BIFF8 xls failed: %v", err)
	}
	if resBIFF.Kind != "excel" || len(resBIFF.Sheets) != 1 || resBIFF.Sheets[0].Name != "SheetA" {
		t.Fatalf("unexpected BIFF8 sheets: %+v", resBIFF)
	}
	if resBIFF.Sheets[0].Rows[0][0] != "Title" || resBIFF.Sheets[0].Rows[0][1] != "99.5" {
		t.Fatalf("unexpected BIFF8 row cells: %#v", resBIFF.Sheets[0].Rows)
	}

	// 4. 加密 FilePass BIFF8 必须给出友好提示错误
	encWorkbook := makeBIFFRecord(biffRecBOF5, make([]byte, 16))
	encWorkbook = append(encWorkbook, makeBIFFRecord(biffRecFilePass, make([]byte, 6))...)
	encOLE := buildMinimalOLE2WithWorkbook(encWorkbook)
	if _, err := ParseOfficePreview("locked.xls", encOLE); err == nil || !strings.Contains(err.Error(), "加密") {
		t.Fatalf("expected encrypted error, got: %v", err)
	}
}

func makeBIFFRecord(id uint16, payload []byte) []byte {
	var b bytes.Buffer
	_ = binary.Write(&b, binary.LittleEndian, id)
	_ = binary.Write(&b, binary.LittleEndian, uint16(len(payload)))
	b.Write(payload)
	return b.Bytes()
}

func buildMinimalBIFF8Workbook() []byte {
	var glob bytes.Buffer
	glob.Write(makeBIFFRecord(biffRecBOF5, make([]byte, 16)))

	// Boundsheet 占位
	bsPayload := make([]byte, 8+len("SheetA"))
	// 稍后填入实际 offset
	bsPayload[6] = byte(len("SheetA"))
	bsPayload[7] = 0
	copy(bsPayload[8:], []byte("SheetA"))

	// SST: 1 个字符串 "Title"
	var sst bytes.Buffer
	_ = binary.Write(&sst, binary.LittleEndian, uint32(1))
	_ = binary.Write(&sst, binary.LittleEndian, uint32(1))
	_ = binary.Write(&sst, binary.LittleEndian, uint16(len("Title")))
	sst.WriteByte(0)
	sst.WriteString("Title")

	sstRec := makeBIFFRecord(biffRecSST, sst.Bytes())
	eofRec := makeBIFFRecord(biffRecEOF, nil)

	sheetOffset := uint32(glob.Len() + 4 + len(bsPayload) + len(sstRec) + len(eofRec))
	binary.LittleEndian.PutUint32(bsPayload[:4], sheetOffset)

	var out bytes.Buffer
	out.Write(glob.Bytes())
	out.Write(makeBIFFRecord(biffRecBoundsheet, bsPayload))
	out.Write(sstRec)
	out.Write(eofRec)

	// SheetA 流
	out.Write(makeBIFFRecord(biffRecBOF5, make([]byte, 16)))

	// LABELSST (0,0) -> sst[0] = "Title"
	ls := make([]byte, 10)
	binary.LittleEndian.PutUint16(ls[0:2], 0)
	binary.LittleEndian.PutUint16(ls[2:4], 0)
	binary.LittleEndian.PutUint32(ls[6:10], 0)
	out.Write(makeBIFFRecord(biffRecLabelSST, ls))

	// NUMBER (0,1) -> 99.5
	num := make([]byte, 14)
	binary.LittleEndian.PutUint16(num[0:2], 0)
	binary.LittleEndian.PutUint16(num[2:4], 1)
	binary.LittleEndian.PutUint64(num[6:14], math.Float64bits(99.5))
	out.Write(makeBIFFRecord(biffRecNumber, num))

	out.Write(eofRec)
	return out.Bytes()
}

func buildMinimalOLE2WithWorkbook(wb []byte) []byte {
	const sectorSize = 512
	wbSectors := (len(wb) + sectorSize - 1) / sectorSize
	if wbSectors == 0 {
		wbSectors = 1
	}
	// 扇区 0: FAT, 扇区 1: Dir, 扇区 2..: Workbook
	totalSectors := 2 + wbSectors
	buf := make([]byte, (1+totalSectors)*sectorSize)

	// Header
	copy(buf[0:8], []byte{0xD0, 0xCF, 0x11, 0xE0, 0xA1, 0xB1, 0x1A, 0xE1})
	binary.LittleEndian.PutUint16(buf[24:26], 0x003E)
	binary.LittleEndian.PutUint16(buf[26:28], 0x0003)
	binary.LittleEndian.PutUint16(buf[28:30], 0xFFFE)
	binary.LittleEndian.PutUint16(buf[30:32], 9) // 512 bytes
	binary.LittleEndian.PutUint16(buf[32:34], 6) // 64 bytes
	binary.LittleEndian.PutUint32(buf[44:48], 1) // 1 FAT sector
	binary.LittleEndian.PutUint32(buf[48:52], 1) // first dir sector = 1
	binary.LittleEndian.PutUint32(buf[56:60], 0) // miniCutoff = 0 强制走主 FAT 流
	binary.LittleEndian.PutUint32(buf[60:64], ole2EndOfChain)
	binary.LittleEndian.PutUint32(buf[68:72], ole2EndOfChain)
	for i := 0; i < 109; i++ {
		if i == 0 {
			binary.LittleEndian.PutUint32(buf[76:80], 0) // FAT at sector 0
		} else {
			binary.LittleEndian.PutUint32(buf[76+i*4:80+i*4], ole2FreeSect)
		}
	}

	// Sector 0: FAT
	fatOff := sectorSize
	for i := 0; i < sectorSize/4; i++ {
		binary.LittleEndian.PutUint32(buf[fatOff+i*4:fatOff+(i+1)*4], ole2FreeSect)
	}
	binary.LittleEndian.PutUint32(buf[fatOff:fatOff+4], 0xFFFFFFFD)      // FATSECT
	binary.LittleEndian.PutUint32(buf[fatOff+4:fatOff+8], ole2EndOfChain) // Dir end
	for s := 0; s < wbSectors; s++ {
		secIdx := 2 + s
		next := uint32(ole2EndOfChain)
		if s+1 < wbSectors {
			next = uint32(secIdx + 1)
		}
		binary.LittleEndian.PutUint32(buf[fatOff+secIdx*4:fatOff+(secIdx+1)*4], next)
	}

	// Sector 1: Dir (Root + Workbook)
	dirOff := sectorSize * 2
	writeDirName := func(entry []byte, s string) {
		runes := []rune(s)
		for i, r := range runes {
			binary.LittleEndian.PutUint16(entry[i*2:i*2+2], uint16(r))
		}
		binary.LittleEndian.PutUint16(entry[64:66], uint16((len(runes)+1)*2))
	}
	// Root Entry
	writeDirName(buf[dirOff:dirOff+128], "Root Entry")
	buf[dirOff+66] = 5
	binary.LittleEndian.PutUint32(buf[dirOff+116:dirOff+120], ole2EndOfChain)

	// Workbook Entry
	wbEntry := buf[dirOff+128 : dirOff+256]
	writeDirName(wbEntry, "Workbook")
	wbEntry[66] = 2
	binary.LittleEndian.PutUint32(wbEntry[116:120], 2)
	binary.LittleEndian.PutUint32(wbEntry[120:124], uint32(len(wb)))

	// Sector 2..: Workbook bytes
	copy(buf[sectorSize*3:], wb)
	return buf
}
