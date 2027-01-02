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
	"time"
)

var (
	ccPresetsMu           sync.Mutex
	ccPresetsPathOverride string
	errInvalidPresetJSON  = errors.New("invalid preset json object")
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

func writeFileAtomicWithBackup(path string, formatted []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}

	// Best-effort backup of previous valid JSON object file.
	if prev, err := os.ReadFile(path); err == nil {
		prevTrimmed := bytes.TrimSpace(prev)
		if len(prevTrimmed) > 0 && prevTrimmed[0] == '{' && json.Valid(prevTrimmed) {
			_ = os.WriteFile(path+".bak", prev, 0o644)
		}
	}

	f, err := os.CreateTemp(dir, ".tmp-*")
	if err != nil {
		return err
	}
	tmpPath := f.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()

	if _, err := f.Write(formatted); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}

	var renameErr error
	for attempt := 0; attempt < 3; attempt++ {
		if attempt > 0 {
			time.Sleep(25 * time.Millisecond)
		}
		renameErr = os.Rename(tmpPath, path)
		if renameErr == nil {
			cleanup = false
			return nil
		}
	}
	return renameErr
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
	if len(trimmed) > 0 && trimmed[0] == '{' && json.Valid(trimmed) {
		return trimmed, true, nil
	}
	// If primary file is damaged, attempt fallback recovery from .bak
	bakRaw, bakErr := os.ReadFile(path + ".bak")
	if bakErr == nil {
		bakTrimmed := bytes.TrimSpace(bakRaw)
		if len(bakTrimmed) > 0 && bakTrimmed[0] == '{' && json.Valid(bakTrimmed) {
			return bakTrimmed, true, nil
		}
	}
	return nil, false, errors.New("invalid cc-presets.json content")
}

func saveCCPresetsFile(path string, raw []byte) error {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || trimmed[0] != '{' || !json.Valid(trimmed) {
		return errInvalidPresetJSON
	}

	var pretty bytes.Buffer
	if err := json.Indent(&pretty, trimmed, "", "  "); err != nil {
		return errInvalidPresetJSON
	}
	pretty.WriteByte('\n')
	return writeFileAtomicWithBackup(path, pretty.Bytes())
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
		r.Body = http.MaxBytesReader(w, r.Body, 2*1024*1024)
		body, err := io.ReadAll(r.Body)
		if err != nil {
			var maxErr *http.MaxBytesError
			if errors.As(err, &maxErr) {
				http.Error(w, "request body too large", http.StatusRequestEntityTooLarge)
				return
			}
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
			if errors.Is(saveErr, errInvalidPresetJSON) {
				http.Error(w, saveErr.Error(), http.StatusBadRequest)
				return
			}
			http.Error(w, saveErr.Error(), http.StatusInternalServerError)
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
