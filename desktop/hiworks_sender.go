package main

import (
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"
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
	ClickPoint(x, y int) bool
	SendCtrlV() bool
	SendEnter() bool
	MinimizeWindow(hwnd uint64)
	GetClipboardText() string
	SetClipboardText(text string) error
	ClearClipboard() error
	WaitModifiersReleased(timeout time.Duration)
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

func isRoomBoundaryRune(r rune) bool {
	if unicode.IsSpace(r) {
		return true
	}
	switch r {
	case '-', '[', ']', '(', ')', '{', '}', ':', '/', '\\', '|', '_', ',', '·', '•':
		return true
	}
	return false
}

// containsRoomWithBoundary matches normRoom inside normTitle only on exact match
// or when normRoom begins at start-of-string, whitespace, or a delimiter.
func containsRoomWithBoundary(normTitle, normRoom string) bool {
	if normTitle == "" || normRoom == "" {
		return false
	}
	if normTitle == normRoom {
		return true
	}
	offset := 0
	for offset <= len(normTitle)-len(normRoom) {
		idx := strings.Index(normTitle[offset:], normRoom)
		if idx < 0 {
			return false
		}
		matchStart := offset + idx
		if matchStart == 0 {
			return true
		}
		prev, _ := utf8.DecodeLastRuneInString(normTitle[:matchStart])
		if isRoomBoundaryRune(prev) {
			return true
		}
		_, size := utf8.DecodeRuneInString(normTitle[matchStart:])
		if size <= 0 {
			size = 1
		}
		offset = matchStart + size
	}
	return false
}

func titleMatchesRoom(windowTitle, roomName string) bool {
	normRoom := strings.ToLower(normalizeRoomTitle(roomName))
	normTitle := strings.ToLower(normalizeRoomTitle(windowTitle))
	return containsRoomWithBoundary(normTitle, normRoom)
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
		if containsRoomWithBoundary(normTitle, target) {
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

type clipboardGuard struct {
	backend  WindowBackend
	touched  bool
	previous string
}

func (g *clipboardGuard) beforeWrite() {
	if g == nil || g.backend == nil || g.touched {
		return
	}
	g.previous = g.backend.GetClipboardText()
	g.touched = true
}

func (g *clipboardGuard) restore() {
	if g == nil || g.backend == nil || !g.touched {
		return
	}
	if g.previous != "" {
		_ = g.backend.SetClipboardText(g.previous)
		return
	}
	_ = g.backend.ClearClipboard()
}

func normalizedRoomKey(roomName string) string {
	key := strings.ToLower(normalizeRoomTitle(roomName))
	if key == "" {
		return strings.ToLower(strings.TrimSpace(roomName))
	}
	return key
}

// SendToRoom safely pastes (and optionally sends via Enter) a message into a single chat room.
func (s *HiworksSender) SendToRoom(roomName, message string, safetyModeOverride *bool, restoreClipboard bool) SendResult {
	var guard *clipboardGuard
	if restoreClipboard && s.Backend != nil {
		guard = &clipboardGuard{backend: s.Backend}
		defer guard.restore()
	}
	return s.sendToRoomInternal(roomName, nil, message, safetyModeOverride, guard)
}

func (s *HiworksSender) sendToRoomInternal(
	roomName string,
	preResolvedTarget *WindowInfo,
	message string,
	safetyModeOverride *bool,
	clipGuard *clipboardGuard,
) SendResult {
	if s.Backend == nil {
		return SendResult{
			RoomName: roomName,
			Success:  false,
			Status:   "error",
			Detail:   "Windows 환경에서만 메신저 자동 전송을 지원합니다.",
		}
	}

	target := preResolvedTarget
	if target == nil {
		target = s.FindChatWindow(roomName, nil)
	}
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

	s.Backend.WaitModifiersReleased(300 * time.Millisecond)

	if !s.Backend.ActivateWindow(target.HWND) {
		return SendResult{
			RoomName: roomName,
			Success:  false,
			Status:   "verification_failed",
			Detail:   "채팅방 창을 활성화하지 못했습니다.",
		}
	}

	s.sleep(150 * time.Millisecond)

	// 1st focus verification: right before click.
	fgBeforePaste := s.verifyForeground(*target, roomName)
	if fgBeforePaste == nil {
		return SendResult{
			RoomName: roomName,
			Success:  false,
			Status:   "verification_failed",
			Detail:   "포커스 검증 실패: 대상 하이웍스 채팅방 창이 활성화되지 않았습니다.",
		}
	}

	if fgBeforePaste.Rect.Right <= fgBeforePaste.Rect.Left || fgBeforePaste.Rect.Bottom <= fgBeforePaste.Rect.Top {
		return SendResult{
			RoomName: roomName,
			Success:  false,
			Status:   "error",
			Detail:   "채팅방 창 좌표(크기)를 확인할 수 없습니다.",
		}
	}

	clickX, clickY := s.computeInputPoint(fgBeforePaste.Rect)
	if !s.Backend.ClickPoint(clickX, clickY) {
		return SendResult{
			RoomName: roomName,
			Success:  false,
			Status:   "error",
			Detail:   "입력 전송이 차단되었습니다. 하이웍스가 관리자 권한으로 실행 중인지 확인해 주세요.",
		}
	}
	s.sleep(50 * time.Millisecond)

	winMessage := strings.ReplaceAll(strings.ReplaceAll(message, "\r\n", "\n"), "\n", "\r\n")
	clipGuard.beforeWrite()
	if err := s.Backend.SetClipboardText(winMessage); err != nil {
		return SendResult{
			RoomName: roomName,
			Success:  false,
			Status:   "error",
			Detail:   "클립보드에 메시지를 복사하지 못했습니다.",
		}
	}

	// Pre-paste focus re-verification after clicking the input box.
	if s.verifyForeground(*target, roomName) == nil {
		return SendResult{
			RoomName: roomName,
			Success:  false,
			Status:   "verification_failed",
			Detail:   "붙여넣기 직전 포커스가 변경되어 오발송 방지를 위해 중단했습니다.",
		}
	}

	if !s.Backend.SendCtrlV() {
		return SendResult{
			RoomName: roomName,
			Success:  false,
			Status:   "error",
			Detail:   "입력 전송이 차단되었습니다. 하이웍스가 관리자 권한으로 실행 중인지 확인해 주세요.",
		}
	}
	s.sleep(250 * time.Millisecond)

	if pasteOnly {
		return SendResult{
			RoomName: roomName,
			Success:  true,
			Status:   "pasted_only",
			Detail:   "입력창에 붙여넣기 완료 (안전모드: Enter 직접 입력)",
		}
	}

	// Pre-Enter focus verification: right before Enter.
	fgBeforeEnter := s.verifyForeground(*target, roomName)
	if fgBeforeEnter == nil {
		return SendResult{
			RoomName: roomName,
			Success:  false,
			Status:   "verification_failed",
			Detail:   "전송 직전 포커스가 변경되어 오발송 방지를 위해 중단했습니다.",
		}
	}

	if !s.Backend.SendEnter() {
		return SendResult{
			RoomName: roomName,
			Success:  false,
			Status:   "error",
			Detail:   "입력 전송이 차단되었습니다. 하이웍스가 관리자 권한으로 실행 중인지 확인해 주세요.",
		}
	}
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

	var clipGuard *clipboardGuard
	if s.Backend != nil {
		clipGuard = &clipboardGuard{backend: s.Backend}
		defer clipGuard.restore()
	}

	seenRooms := make(map[string]bool, len(roomNames))
	seenHWNDs := make(map[uint64]bool, len(roomNames))

	for _, rawRoom := range roomNames {
		roomName := strings.TrimSpace(rawRoom)
		if roomName == "" {
			continue
		}
		roomKey := normalizedRoomKey(roomName)
		if seenRooms[roomKey] {
			continue
		}
		seenRooms[roomKey] = true

		if s.Backend == nil {
			results = append(results, s.sendToRoomInternal(roomName, nil, message, safetyModeOverride, nil))
			continue
		}

		target := s.FindChatWindow(roomName, nil)
		if target == nil {
			results = append(results, SendResult{
				RoomName: roomName,
				Success:  false,
				Status:   "window_not_found",
				Detail:   "열려 있는 하이웍스 채팅방 창을 찾을 수 없습니다.",
			})
			continue
		}
		if seenHWNDs[target.HWND] {
			continue
		}
		seenHWNDs[target.HWND] = true

		res := s.sendToRoomInternal(roomName, target, message, safetyModeOverride, clipGuard)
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
	afterSend func(pasteOnly bool, anyActivated bool),
) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, 512*1024)
		var req struct {
			Rooms              []string `json:"rooms"`
			Message            string   `json:"message"`
			SafetyModeOverride *bool    `json:"safety_mode_override"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			var maxErr *http.MaxBytesError
			if errors.As(err, &maxErr) {
				http.Error(w, "request body too large", http.StatusRequestEntityTooLarge)
				return
			}
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}

		cleanedRooms := make([]string, 0, len(req.Rooms))
		seenRooms := make(map[string]bool, len(req.Rooms))
		for _, room := range req.Rooms {
			cr := strings.TrimSpace(room)
			if cr == "" {
				continue
			}
			key := normalizedRoomKey(cr)
			if seenRooms[key] {
				continue
			}
			seenRooms[key] = true
			cleanedRooms = append(cleanedRooms, cr)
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
		anyActivated := false
		defer func() {
			if afterSend != nil {
				afterSend(pasteOnly, anyActivated)
			}
		}()

		sender := &HiworksSender{Config: cfg, Backend: backend}
		results := sender.SendToMultipleRooms(cleanedRooms, req.Message, req.SafetyModeOverride)
		for _, res := range results {
			if res.Status != "window_not_found" {
				anyActivated = true
				break
			}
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
