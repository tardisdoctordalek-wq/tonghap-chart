package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

var (
	hiworksConfigMu           sync.Mutex
	hiworksConfigPathOverride string
)

// PlanRoomRule defines a chat room auto-selection rule for Plan multi-room transfer.
type PlanRoomRule struct {
	RoomName     string   `json:"room_name"`
	Keywords     []string `json:"keywords"`
	AlwaysSelect bool     `json:"always_select"`
	Enabled      bool     `json:"enabled"`
}

// HiworksConfig stores local non-PHI settings for Hiworks Plan transfer.
type HiworksConfig struct {
	AutoOpenOnPlanCopy        bool           `json:"auto_open_on_plan_copy"`
	PlanRooms                 []PlanRoomRule `json:"plan_rooms"`
	HiworksProcessKeywords    []string       `json:"hiworks_process_keywords"`
	StrictProcessCheck        bool           `json:"strict_process_check"`
	SafetyModePasteOnly       bool           `json:"safety_mode_paste_only"`
	InputBoxBottomOffsetPx    int            `json:"input_box_bottom_offset_px"`
	SendDelayMs               int            `json:"send_delay_ms"`
	RestoreMinimizedAfterSend bool           `json:"restore_minimized_after_send"`
}

type rawHiworksConfig struct {
	AutoOpenOnPlanCopy        *bool          `json:"auto_open_on_plan_copy"`
	PlanRooms                 *[]rawPlanRule `json:"plan_rooms"`
	HiworksProcessKeywords    *[]string      `json:"hiworks_process_keywords"`
	StrictProcessCheck        *bool          `json:"strict_process_check"`
	SafetyModePasteOnly       *bool          `json:"safety_mode_paste_only"`
	InputBoxBottomOffsetPx    *int           `json:"input_box_bottom_offset_px"`
	SendDelayMs               *int           `json:"send_delay_ms"`
	RestoreMinimizedAfterSend *bool          `json:"restore_minimized_after_send"`
}

type rawPlanRule struct {
	RoomName     string          `json:"room_name"`
	Keywords     json.RawMessage `json:"keywords"`
	AlwaysSelect *bool           `json:"always_select"`
	Enabled      *bool           `json:"enabled"`
}

// DefaultHiworksConfig returns default Hiworks Plan transfer configuration.
func DefaultHiworksConfig() HiworksConfig {
	return HiworksConfig{
		AutoOpenOnPlanCopy: false,
		PlanRooms: []PlanRoomRule{
			{
				RoomName:     "xr방",
				Keywords:     []string{"x-ray", "xr", "촬영", "CT", "MRI"},
				AlwaysSelect: false,
				Enabled:      true,
			},
			{
				RoomName:     "진료실",
				Keywords:     []string{"액팅", "침", "부항", "약침", "추나"},
				AlwaysSelect: false,
				Enabled:      true,
			},
			{
				RoomName:     "입퇴원방",
				Keywords:     []string{"입원수속", "퇴원예정", "퇴원", "입원기한"},
				AlwaysSelect: false,
				Enabled:      true,
			},
		},
		HiworksProcessKeywords:    []string{"hiworks", "gabia"},
		StrictProcessCheck:        true,
		SafetyModePasteOnly:       true,
		InputBoxBottomOffsetPx:    75,
		SendDelayMs:               350,
		RestoreMinimizedAfterSend: false,
	}
}

func resolveHiworksConfigPath() string {
	if hiworksConfigPathOverride != "" {
		return hiworksConfigPathOverride
	}
	return filepath.Join(resolveAppDataDir(), "hiworks-config.json")
}

func clampInt(v, minV, maxV int) int {
	if v < minV {
		return minV
	}
	if v > maxV {
		return maxV
	}
	return v
}

func parseKeywordsRaw(raw json.RawMessage) []string {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return []string{}
	}
	var list []string
	if err := json.Unmarshal(trimmed, &list); err == nil {
		out := make([]string, 0, len(list))
		for _, k := range list {
			if ck := strings.TrimSpace(k); ck != "" {
				out = append(out, ck)
			}
		}
		return out
	}
	var single string
	if err := json.Unmarshal(trimmed, &single); err == nil {
		parts := strings.Split(single, ",")
		out := make([]string, 0, len(parts))
		for _, p := range parts {
			if ck := strings.TrimSpace(p); ck != "" {
				out = append(out, ck)
			}
		}
		return out
	}
	return []string{}
}

func decodeAndNormalizeHiworksConfig(raw []byte) (HiworksConfig, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || trimmed[0] != '{' || !json.Valid(trimmed) {
		return DefaultHiworksConfig(), errors.New("invalid hiworks config json object")
	}

	var rc rawHiworksConfig
	if err := json.Unmarshal(trimmed, &rc); err != nil {
		return DefaultHiworksConfig(), err
	}

	cfg := DefaultHiworksConfig()
	if rc.AutoOpenOnPlanCopy != nil {
		cfg.AutoOpenOnPlanCopy = *rc.AutoOpenOnPlanCopy
	}
	if rc.StrictProcessCheck != nil {
		cfg.StrictProcessCheck = *rc.StrictProcessCheck
	}
	if rc.SafetyModePasteOnly != nil {
		cfg.SafetyModePasteOnly = *rc.SafetyModePasteOnly
	}
	if rc.RestoreMinimizedAfterSend != nil {
		cfg.RestoreMinimizedAfterSend = *rc.RestoreMinimizedAfterSend
	}

	if rc.PlanRooms != nil {
		rooms := make([]PlanRoomRule, 0, len(*rc.PlanRooms))
		for _, r := range *rc.PlanRooms {
			name := strings.TrimSpace(r.RoomName)
			if name == "" {
				continue
			}
			enabled := true
			if r.Enabled != nil {
				enabled = *r.Enabled
			}
			always := false
			if r.AlwaysSelect != nil {
				always = *r.AlwaysSelect
			}
			rooms = append(rooms, PlanRoomRule{
				RoomName:     name,
				Keywords:     parseKeywordsRaw(r.Keywords),
				AlwaysSelect: always,
				Enabled:      enabled,
			})
		}
		cfg.PlanRooms = rooms
	}

	if rc.HiworksProcessKeywords != nil {
		kws := make([]string, 0, len(*rc.HiworksProcessKeywords))
		for _, k := range *rc.HiworksProcessKeywords {
			if ck := strings.TrimSpace(k); ck != "" {
				kws = append(kws, ck)
			}
		}
		if len(kws) > 0 {
			cfg.HiworksProcessKeywords = kws
		}
	}

	if rc.InputBoxBottomOffsetPx != nil && *rc.InputBoxBottomOffsetPx > 0 {
		cfg.InputBoxBottomOffsetPx = clampInt(*rc.InputBoxBottomOffsetPx, 20, 500)
	}
	if rc.SendDelayMs != nil && *rc.SendDelayMs > 0 {
		cfg.SendDelayMs = clampInt(*rc.SendDelayMs, 50, 5000)
	}

	return cfg, nil
}

func loadHiworksConfigFile(path string) (HiworksConfig, bool, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return DefaultHiworksConfig(), false, nil
		}
		return DefaultHiworksConfig(), false, err
	}
	if cfg, err := decodeAndNormalizeHiworksConfig(raw); err == nil {
		return cfg, true, nil
	}
	// Fallback recovery from .bak if primary file is damaged.
	bakRaw, bakErr := os.ReadFile(path + ".bak")
	if bakErr == nil {
		if cfg, err := decodeAndNormalizeHiworksConfig(bakRaw); err == nil {
			return cfg, true, nil
		}
	}
	return DefaultHiworksConfig(), false, errors.New("invalid hiworks-config.json content")
}

func saveHiworksConfigFile(path string, cfg HiworksConfig) error {
	formatted, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	formatted = append(formatted, '\n')

	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}

	// Best-effort backup of previous valid file.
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

func loadCurrentHiworksConfig() HiworksConfig {
	path := resolveHiworksConfigPath()
	hiworksConfigMu.Lock()
	cfg, _, err := loadHiworksConfigFile(path)
	hiworksConfigMu.Unlock()
	if err != nil {
		return DefaultHiworksConfig()
	}
	return cfg
}

func handleHiworksConfigAPI(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	path := resolveHiworksConfigPath()

	switch r.Method {
	case http.MethodGet:
		hiworksConfigMu.Lock()
		cfg, exists, err := loadHiworksConfigFile(path)
		hiworksConfigMu.Unlock()
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		resp := struct {
			OK     bool          `json:"ok"`
			Exists bool          `json:"exists"`
			Path   string        `json:"path"`
			Config HiworksConfig `json:"config"`
		}{
			OK:     true,
			Exists: exists,
			Path:   path,
			Config: cfg,
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		_ = json.NewEncoder(w).Encode(resp)

	case http.MethodPost:
		body, err := io.ReadAll(io.LimitReader(r.Body, 512*1024))
		if err != nil {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		var wrapper struct {
			Config json.RawMessage `json:"config"`
		}
		rawCfg := body
		if err := json.Unmarshal(body, &wrapper); err == nil && len(bytes.TrimSpace(wrapper.Config)) > 0 {
			rawCfg = wrapper.Config
		}
		cfg, err := decodeAndNormalizeHiworksConfig(rawCfg)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		hiworksConfigMu.Lock()
		saveErr := saveHiworksConfigFile(path, cfg)
		hiworksConfigMu.Unlock()
		if saveErr != nil {
			http.Error(w, saveErr.Error(), http.StatusInternalServerError)
			return
		}
		resp := struct {
			OK     bool          `json:"ok"`
			Path   string        `json:"path"`
			Config HiworksConfig `json:"config"`
		}{
			OK:     true,
			Path:   path,
			Config: cfg,
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		_ = json.NewEncoder(w).Encode(resp)

	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}
