package main

import (
	"encoding/json"
	"net/http"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

var (
	unreadSuffixRe    = regexp.MustCompile(`\s*(?:\(\d+\)|\[\d+\])\s*$`)
	genericMainTitles = map[string]bool{
		"하이웍스":              true,
		"하이웍스 메신저":          true,
		"hiworks":           true,
		"hiworks messenger": true,
	}
	hiworksSendMu sync.Mutex
)

// WindowRect represents window bounds in screen coordinates.
type WindowRect struct {
	Left   int `json:"left"`
	Top    int `json:"top"`
	Right  int `json:"right"`
	Bottom int `json:"bottom"`
}

// WindowInfo describes an open or minimized desktop window.
type WindowInfo struct {
	HWND        uint64     `json:"hwnd"`
	Title       string     `json:"title"`
	ProcessName string     `json:"process_name"`
	IsMinimized bool       `json:"is_minimized"`
	Rect        WindowRect `json:"rect"`
}

// SendResult captures the outcome of sending a message to one chat room.
type SendResult struct {
	RoomName string `json:"room_name"`
	Success  bool   `json:"success"`
	Status   string `json:"status"` // "sent" | "pasted_only" | "window_not_found" | "verification_failed" | "error"
	Detail   string `json:"detail"`
}

// WindowBackend abstracts OS window and input operations for testability.
type WindowBackend interface {
	ListWindows() []WindowInfo
	GetForegroundWindow() *WindowInfo
	ActivateWindow(hwnd uint64) bool
	ClickPoint(x, y int)
	SendCtrlV()
	SendEnter()
	MinimizeWindow(hwnd uint64)
	GetClipboardText() string
	SetClipboardText(text string) error
}

func normalizeRoomTitle(title string) string {
	cleaned := strings.TrimSpace(title)
	for {
		updated := strings.TrimSpace(unreadSuffixRe.ReplaceAllString(cleaned, ""))
		if updated == cleaned {
			break
		}
		cleaned = updated
	}
	return cleaned
}

func titleMatchesRoom(windowTitle, roomName string) bool {
	normRoom := strings.ToLower(normalizeRoomTitle(roomName))
	normTitle := strings.ToLower(normalizeRoomTitle(windowTitle))
	if normRoom == "" || normTitle == "" {
		return false
	}
	return normTitle == normRoom || strings.Contains(normTitle, normRoom)
}

// HiworksSender locates open Hiworks chat windows and sends messages with dual focus verification.
type HiworksSender struct {
	Config  HiworksConfig
	Backend WindowBackend
	Sleep   func(time.Duration)
}

func (s *HiworksSender) sleep(d time.Duration) {
	if s.Sleep != nil {
		s.Sleep(d)
		return
	}
	time.Sleep(d)
}

// IsHiworksWindow checks whether a window matches configured Hiworks process keywords.
func (s *HiworksSender) IsHiworksWindow(win WindowInfo) bool {
	if !s.Config.StrictProcessCheck {
		return true
	}
	proc := strings.ToLower(win.ProcessName)
	var keywords []string
	for _, kw := range s.Config.HiworksProcessKeywords {
		if ck := strings.ToLower(strings.TrimSpace(kw)); ck != "" {
			keywords = append(keywords, ck)
		}
	}
	if len(keywords) == 0 {
		return true
	}
	for _, kw := range keywords {
		if strings.Contains(proc, kw) {
			return true
		}
	}
	return false
}

// ListHiworksWindows lists visible windows, filtered to Hiworks unless includeAll is true.
func (s *HiworksSender) ListHiworksWindows(includeAll bool) []WindowInfo {
	if s.Backend == nil {
		return []WindowInfo{}
	}
	windows := s.Backend.ListWindows()
	if includeAll {
		if windows == nil {
			return []WindowInfo{}
		}
		return windows
	}
	filtered := make([]WindowInfo, 0, len(windows))
	for _, w := range windows {
		if s.IsHiworksWindow(w) {
			filtered = append(filtered, w)
		}
	}
	return filtered
}

// FindChatWindow finds a matching open/minimized Hiworks chat window without using Ctrl+F.
func (s *HiworksSender) FindChatWindow(roomName string, windows []WindowInfo) *WindowInfo {
	target := strings.ToLower(normalizeRoomTitle(roomName))
	if target == "" {
		return nil
	}

	candidates := windows
	if candidates == nil {
		candidates = s.ListHiworksWindows(false)
	}
	filtered := make([]WindowInfo, 0, len(candidates))
	for _, w := range candidates {
		if s.IsHiworksWindow(w) {
			filtered = append(filtered, w)
		}
	}

	// Priority 1: exact normalized title match (case-insensitive).
	for i := range filtered {
		if strings.ToLower(normalizeRoomTitle(filtered[i].Title)) == target {
			win := filtered[i]
			return &win
		}
	}

	// Priority 2: substring match (excluding generic main messenger titles unless explicitly targeted).
	var subMatches []WindowInfo
	for _, w := range filtered {
		normTitle := strings.ToLower(normalizeRoomTitle(w.Title))
		if genericMainTitles[normTitle] && !genericMainTitles[target] {
			continue
		}
		if strings.Contains(normTitle, target) {
			subMatches = append(subMatches, w)
		}
	}
	if len(subMatches) > 0 {
		sort.SliceStable(subMatches, func(i, j int) bool {
			return len([]rune(normalizeRoomTitle(subMatches[i].Title))) < len([]rune(normalizeRoomTitle(subMatches[j].Title)))
		})
		win := subMatches[0]
		return &win
	}
	return nil
}

func (s *HiworksSender) verifyForeground(target WindowInfo, roomName string) *WindowInfo {
	if s.Backend == nil {
		return nil
	}
	fg := s.Backend.GetForegroundWindow()
	if fg == nil {
		return nil
	}
	if fg.HWND != target.HWND {
		return nil
	}
	if !s.IsHiworksWindow(*fg) {
		return nil
	}
	if !titleMatchesRoom(fg.Title, roomName) {
		return nil
	}
	return fg
}

func (s *HiworksSender) computeInputPoint(rect WindowRect) (int, int) {
	width := rect.Right - rect.Left
	if width < 1 {
		width = 1
	}
	half := width / 2
	if half < 20 {
		half = 20
	}
	x := rect.Left + half
	y := rect.Bottom - s.Config.InputBoxBottomOffsetPx
	if y < rect.Top+20 {
		y = rect.Top + 20
	}
	return x, y
}

// SendToRoom safely pastes (and optionally sends via Enter) a message into a single chat room.
func (s *HiworksSender) SendToRoom(roomName, message string, safetyModeOverride *bool, restoreClipboard bool) SendResult {
	if s.Backend == nil {
		return SendResult{
			RoomName: roomName,
			Success:  false,
			Status:   "error",
			Detail:   "Windows 환경에서만 메신저 자동 전송을 지원합니다.",
		}
	}

	target := s.FindChatWindow(roomName, nil)
	if target == nil {
		return SendResult{
			RoomName: roomName,
			Success:  false,
			Status:   "window_not_found",
			Detail:   "열려 있는 하이웍스 채팅방 창을 찾을 수 없습니다.",
		}
	}

	wasMinimized := target.IsMinimized
	pasteOnly := s.Config.SafetyModePasteOnly
	if safetyModeOverride != nil {
		pasteOnly = *safetyModeOverride
	}

	previousClipboard := ""
	if restoreClipboard {
		previousClipboard = s.Backend.GetClipboardText()
		defer func() {
			if previousClipboard != "" {
				_ = s.Backend.SetClipboardText(previousClipboard)
			}
		}()
	}

	if !s.Backend.ActivateWindow(target.HWND) {
		return SendResult{
			RoomName: roomName,
			Success:  false,
			Status:   "verification_failed",
			Detail:   "채팅방 창을 활성화하지 못했습니다.",
		}
	}

	s.sleep(150 * time.Millisecond)

	// 1st focus verification: right before click & paste.
	fgBeforePaste := s.verifyForeground(*target, roomName)
	if fgBeforePaste == nil {
		return SendResult{
			RoomName: roomName,
			Success:  false,
			Status:   "verification_failed",
			Detail:   "포커스 검증 실패: 대상 하이웍스 채팅방 창이 활성화되지 않았습니다.",
		}
	}

	clickX, clickY := s.computeInputPoint(fgBeforePaste.Rect)
	s.Backend.ClickPoint(clickX, clickY)
	s.sleep(50 * time.Millisecond)

	winMessage := strings.ReplaceAll(strings.ReplaceAll(message, "\r\n", "\n"), "\n", "\r\n")
	if err := s.Backend.SetClipboardText(winMessage); err != nil {
		return SendResult{
			RoomName: roomName,
			Success:  false,
			Status:   "error",
			Detail:   "클립보드에 메시지를 복사하지 못했습니다.",
		}
	}

	s.Backend.SendCtrlV()
	s.sleep(120 * time.Millisecond)

	if pasteOnly {
		return SendResult{
			RoomName: roomName,
			Success:  true,
			Status:   "pasted_only",
			Detail:   "입력창에 붙여넣기 완료 (안전모드: Enter 직접 입력)",
		}
	}

	// 2nd focus verification: right before Enter.
	fgBeforeEnter := s.verifyForeground(*target, roomName)
	if fgBeforeEnter == nil {
		return SendResult{
			RoomName: roomName,
			Success:  false,
			Status:   "verification_failed",
			Detail:   "전송 직전 포커스가 변경되어 오발송 방지를 위해 중단했습니다.",
		}
	}

	s.Backend.SendEnter()
	delay := time.Duration(s.Config.SendDelayMs) * time.Millisecond
	if delay < 50*time.Millisecond {
		delay = 50 * time.Millisecond
	}
	s.sleep(delay)

	if wasMinimized && s.Config.RestoreMinimizedAfterSend {
		s.Backend.MinimizeWindow(target.HWND)
	}

	return SendResult{
		RoomName: roomName,
		Success:  true,
		Status:   "sent",
		Detail:   "전송 완료",
	}
}

// SendToMultipleRooms sequentially sends the same message to multiple chat rooms.
func (s *HiworksSender) SendToMultipleRooms(roomNames []string, message string, safetyModeOverride *bool) []SendResult {
	results := make([]SendResult, 0, len(roomNames))
	if len(roomNames) == 0 {
		return results
	}

	previousClipboard := ""
	if s.Backend != nil {
		previousClipboard = s.Backend.GetClipboardText()
		defer func() {
			if previousClipboard != "" {
				_ = s.Backend.SetClipboardText(previousClipboard)
			}
		}()
	}

	for _, roomName := range roomNames {
		res := s.SendToRoom(roomName, message, safetyModeOverride, false)
		results = append(results, res)
		if res.Status == "verification_failed" {
			break
		}
	}
	return results
}

func makeHiworksWindowsHandler(backend WindowBackend) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if r.Method != http.MethodGet {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		allParam := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("all")))
		includeAll := allParam == "1" || allParam == "true"

		cfg := loadCurrentHiworksConfig()
		sender := &HiworksSender{Config: cfg, Backend: backend}
		windows := sender.ListHiworksWindows(includeAll)

		resp := struct {
			OK      bool         `json:"ok"`
			Windows []WindowInfo `json:"windows"`
		}{
			OK:      true,
			Windows: windows,
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		_ = json.NewEncoder(w).Encode(resp)
	}
}

func makeHiworksSendHandler(
	backend WindowBackend,
	beforeSend func(pasteOnly bool),
	afterSend func(pasteOnly bool),
) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		var req struct {
			Rooms              []string `json:"rooms"`
			Message            string   `json:"message"`
			SafetyModeOverride *bool    `json:"safety_mode_override"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}

		cleanedRooms := make([]string, 0, len(req.Rooms))
		for _, room := range req.Rooms {
			if cr := strings.TrimSpace(room); cr != "" {
				cleanedRooms = append(cleanedRooms, cr)
			}
		}
		if len(cleanedRooms) == 0 {
			http.Error(w, "전송할 채팅방을 1개 이상 선택해 주세요.", http.StatusBadRequest)
			return
		}
		if strings.TrimSpace(req.Message) == "" {
			http.Error(w, "전송할 내용이 비어 있습니다.", http.StatusBadRequest)
			return
		}

		hiworksSendMu.Lock()
		defer hiworksSendMu.Unlock()

		cfg := loadCurrentHiworksConfig()
		pasteOnly := cfg.SafetyModePasteOnly
		if req.SafetyModeOverride != nil {
			pasteOnly = *req.SafetyModeOverride
		}

		if beforeSend != nil {
			beforeSend(pasteOnly)
		}
		sender := &HiworksSender{Config: cfg, Backend: backend}
		results := sender.SendToMultipleRooms(cleanedRooms, req.Message, req.SafetyModeOverride)
		if afterSend != nil {
			afterSend(pasteOnly)
		}

		resp := struct {
			OK        bool         `json:"ok"`
			PasteOnly bool         `json:"paste_only"`
			Results   []SendResult `json:"results"`
		}{
			OK:        true,
			PasteOnly: pasteOnly,
			Results:   results,
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		_ = json.NewEncoder(w).Encode(resp)
	}
}
