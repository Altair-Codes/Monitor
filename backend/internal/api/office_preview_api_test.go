package api

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestOfficePreviewEndpoint(t *testing.T) {
	app := &ServerApp{Mode: "standalone"}
	router := SetupRouter(app)

	var zipBuf bytes.Buffer
	zw := zip.NewWriter(&zipBuf)
	w, _ := zw.Create("xl/worksheets/sheet1.xml")
	_, _ = w.Write([]byte(`<worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><sheetData><row r="1"><c r="A1" t="inlineStr"><is><t>Hello</t></is></c></row></sheetData></worksheet>`))
	_ = zw.Close()

	req := httptest.NewRequest(http.MethodPost, "/api/tools/office-preview?filename=sample.xlsx", bytes.NewReader(zipBuf.Bytes()))
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d (%s)", rec.Code, rec.Body.String())
	}
	var resp struct {
		Data struct {
			Kind   string `json:"kind"`
			Sheets []struct {
				Rows [][]string `json:"rows"`
			} `json:"sheets"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("unmarshal response failed: %v", err)
	}
	if resp.Data.Kind != "excel" || len(resp.Data.Sheets) != 1 || resp.Data.Sheets[0].Rows[0][0] != "Hello" {
		t.Fatalf("unexpected response data: %+v", resp.Data)
	}
}
