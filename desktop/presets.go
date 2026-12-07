package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sync"
)

var (
	ccPresetsMu           sync.Mutex
	ccPresetsPathOverride string
)

func resolveAppDataDir() string {
	if localAppData := os.Getenv("LOCALAPPDATA"); localAppData != "" {
		return filepath.Join(localAppData, "TonghapChart")
	}
	if cfgDir, err := os.UserConfigDir(); err == nil && cfgDir != "" {
		return filepath.Join(cfgDir, "TonghapChart")
	}
	if exePath, err := os.Executable(); err == nil && exePath != "" {
		return filepath.Join(filepath.Dir(exePath), "TonghapChartData")
	}
	return filepath.Join(os.TempDir(), "TonghapChart")
}

func resolveCCPresetsPath() string {
	if ccPresetsPathOverride != "" {
		return ccPresetsPathOverride
	}
	return filepath.Join(resolveAppDataDir(), "cc-presets.json")
}

func loadCCPresetsFile(path string) ([]byte, bool, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, false, nil
		}
		return nil, false, err
	}
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) > 0 && json.Valid(trimmed) {
		return trimmed, true, nil
	}
	// If primary file is damaged, attempt fallback recovery from .bak
	bakRaw, bakErr := os.ReadFile(path + ".bak")
	if bakErr == nil {
		bakTrimmed := bytes.TrimSpace(bakRaw)
		if len(bakTrimmed) > 0 && json.Valid(bakTrimmed) {
			return bakTrimmed, true, nil
		}
	}
	return nil, false, errors.New("invalid cc-presets.json content")
}

func saveCCPresetsFile(path string, raw []byte) error {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || trimmed[0] != '{' || !json.Valid(trimmed) {
		return errors.New("invalid preset json object")
	}

	var pretty bytes.Buffer
	if err := json.Indent(&pretty, trimmed, "", "  "); err != nil {
		return err
	}
	pretty.WriteByte('\n')
	formatted := pretty.Bytes()

	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}

	// Best-effort backup of previous valid file
	if prev, err := os.ReadFile(path); err == nil && json.Valid(bytes.TrimSpace(prev)) {
		_ = os.WriteFile(path+".bak", prev, 0o644)
	}

	tmpPath := path + ".tmp"
	f, err := os.OpenFile(tmpPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}
	if _, err := f.Write(formatted); err != nil {
		_ = f.Close()
		_ = os.Remove(tmpPath)
		return err
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		_ = os.Remove(tmpPath)
		return err
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	return os.Rename(tmpPath, path)
}

func handleCCPresetsAPI(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	path := resolveCCPresetsPath()

	switch r.Method {
	case http.MethodGet:
		ccPresetsMu.Lock()
		data, exists, err := loadCCPresetsFile(path)
		ccPresetsMu.Unlock()
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		resp := struct {
			OK     bool            `json:"ok"`
			Exists bool            `json:"exists"`
			Path   string          `json:"path"`
			Data   json.RawMessage `json:"data"`
		}{
			OK:     true,
			Exists: exists,
			Path:   path,
		}
		if exists && len(data) > 0 {
			resp.Data = json.RawMessage(data)
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		_ = json.NewEncoder(w).Encode(resp)

	case http.MethodPost:
		body, err := io.ReadAll(io.LimitReader(r.Body, 2*1024*1024))
		if err != nil {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		var req struct {
			Data json.RawMessage `json:"data"`
		}
		if err := json.Unmarshal(body, &req); err != nil || len(bytes.TrimSpace(req.Data)) == 0 {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		ccPresetsMu.Lock()
		saveErr := saveCCPresetsFile(path, req.Data)
		ccPresetsMu.Unlock()
		if saveErr != nil {
			http.Error(w, saveErr.Error(), http.StatusBadRequest)
			return
		}
		resp := struct {
			OK   bool   `json:"ok"`
			Path string `json:"path"`
		}{
			OK:   true,
			Path: path,
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		_ = json.NewEncoder(w).Encode(resp)

	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}
