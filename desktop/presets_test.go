package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestCCPresetsAPIRoundTripAndBackupRecovery(t *testing.T) {
	tmpDir := t.TempDir()
	target := filepath.Join(tmpDir, "TonghapChart", "cc-presets.json")
	ccPresetsPathOverride = target
	defer func() { ccPresetsPathOverride = "" }()

	// 1. Initial GET when file does not exist
	req1 := httptest.NewRequest(http.MethodGet, "/api/cc-presets", nil)
	rec1 := httptest.NewRecorder()
	handleCCPresetsAPI(rec1, req1)
	if rec1.Code != http.StatusOK {
		t.Fatalf("expected 200 on initial GET, got %d", rec1.Code)
	}
	var resp1 struct {
		OK     bool            `json:"ok"`
		Exists bool            `json:"exists"`
		Data   json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(rec1.Body.Bytes(), &resp1); err != nil {
		t.Fatalf("unmarshal initial GET: %v", err)
	}
	if !resp1.OK || resp1.Exists {
		t.Fatalf("expected ok=true, exists=false, got %+v", resp1)
	}

	// 2. POST valid presets store
	payload := `{"data":{"version":1,"updatedAt":"2026-12-07T03:00:00Z","presets":{"ta":{"경항부":[{"id":"p1","name":"승모근","text":"뒷목 뻐근함"}]},"gb":{}}}}`
	req2 := httptest.NewRequest(http.MethodPost, "/api/cc-presets", bytes.NewBufferString(payload))
	rec2 := httptest.NewRecorder()
	handleCCPresetsAPI(rec2, req2)
	if rec2.Code != http.StatusOK {
		t.Fatalf("expected 200 on POST, got %d (%s)", rec2.Code, rec2.Body.String())
	}
	if _, err := os.Stat(target); err != nil {
		t.Fatalf("expected cc-presets.json on disk: %v", err)
	}

	// 3. Second POST creates .bak of previous valid file
	payload2 := `{"data":{"version":1,"updatedAt":"2026-12-07T03:05:00Z","presets":{"ta":{"경항부":[{"id":"p1","name":"승모근","text":"뒷목 뻐근함"},{"id":"p2","name":"회전통","text":"좌우 회전 시 통증"}]},"gb":{}}}}`
	req2b := httptest.NewRequest(http.MethodPost, "/api/cc-presets", bytes.NewBufferString(payload2))
	rec2b := httptest.NewRecorder()
	handleCCPresetsAPI(rec2b, req2b)
	if rec2b.Code != http.StatusOK {
		t.Fatalf("expected 200 on second POST, got %d", rec2b.Code)
	}
	if _, err := os.Stat(target + ".bak"); err != nil {
		t.Fatalf("expected cc-presets.json.bak on disk: %v", err)
	}

	// 4. GET reads saved presets
	req3 := httptest.NewRequest(http.MethodGet, "/api/cc-presets", nil)
	rec3 := httptest.NewRecorder()
	handleCCPresetsAPI(rec3, req3)
	if rec3.Code != http.StatusOK {
		t.Fatalf("expected 200 on GET, got %d", rec3.Code)
	}
	var resp3 struct {
		OK     bool `json:"ok"`
		Exists bool `json:"exists"`
		Data   struct {
			Version int `json:"version"`
			Presets struct {
				TA map[string][]struct {
					ID   string `json:"id"`
					Name string `json:"name"`
					Text string `json:"text"`
				} `json:"ta"`
			} `json:"presets"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec3.Body.Bytes(), &resp3); err != nil {
		t.Fatalf("unmarshal GET: %v", err)
	}
	if !resp3.Exists || len(resp3.Data.Presets.TA["경항부"]) != 2 {
		t.Fatalf("unexpected GET data: %+v", resp3)
	}

	// 5. Invalid JSON POST does not corrupt existing file
	badReq := httptest.NewRequest(http.MethodPost, "/api/cc-presets", bytes.NewBufferString(`{"data":"not-an-object"}`))
	badRec := httptest.NewRecorder()
	handleCCPresetsAPI(badRec, badReq)
	if badRec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 on non-object data, got %d", badRec.Code)
	}

	// 6. Simulate corrupted primary file -> recovers from .bak
	if err := os.WriteFile(target, []byte("{corrupted"), 0o644); err != nil {
		t.Fatalf("corrupt file write: %v", err)
	}
	req4 := httptest.NewRequest(http.MethodGet, "/api/cc-presets", nil)
	rec4 := httptest.NewRecorder()
	handleCCPresetsAPI(rec4, req4)
	if rec4.Code != http.StatusOK {
		t.Fatalf("expected 200 via .bak recovery, got %d", rec4.Code)
	}
}
