package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"
)

type mockWindowBackend struct {
	windows            []WindowInfo
	fg                 *WindowInfo
	fgSequence         []*WindowInfo
	fgCallCount        int
	clipboard          string
	activateOK         bool
	failClick          bool
	failCtrlV          bool
	failEnter          bool
	activated          []uint64
	clicks             [][2]int
	ctrlVCount         int
	enterCount         int
	minimized          []uint64
	getClipCount       int
	setClipEvents      []string
	clearClipCount     int
	waitModifiersCount int
}

func (m *mockWindowBackend) ListWindows() []WindowInfo {
	return m.windows
}

func (m *mockWindowBackend) GetForegroundWindow() *WindowInfo {
	if m.fgCallCount < len(m.fgSequence) {
		w := m.fgSequence[m.fgCallCount]
		m.fgCallCount++
		return w
	}
	return m.fg
}

func (m *mockWindowBackend) ActivateWindow(hwnd uint64) bool {
	m.activated = append(m.activated, hwnd)
	if !m.activateOK {
		return false
	}
	for i := range m.windows {
		if m.windows[i].HWND == hwnd {
			w := m.windows[i]
			w.IsMinimized = false
			m.fg = &w
			return true
		}
	}
	return true
}

func (m *mockWindowBackend) ClickPoint(x, y int) bool {
	m.clicks = append(m.clicks, [2]int{x, y})
	return !m.failClick
}

func (m *mockWindowBackend) SendCtrlV() bool {
	if m.failCtrlV {
		return false
	}
	m.ctrlVCount++
	return true
}

func (m *mockWindowBackend) SendEnter() bool {
	if m.failEnter {
		return false
	}
	m.enterCount++
	return true
}

func (m *mockWindowBackend) MinimizeWindow(hwnd uint64) {
	m.minimized = append(m.minimized, hwnd)
}

func (m *mockWindowBackend) GetClipboardText() string {
	m.getClipCount++
	return m.clipboard
}

func (m *mockWindowBackend) SetClipboardText(text string) error {
	m.clipboard = text
	m.setClipEvents = append(m.setClipEvents, text)
	return nil
}

func (m *mockWindowBackend) ClearClipboard() error {
	m.clipboard = ""
	m.clearClipCount++
	return nil
}

func (m *mockWindowBackend) WaitModifiersReleased(time.Duration) {
	m.waitModifiersCount++
}

func noopSleep(time.Duration) {}

func TestDefaultHiworksConfig(t *testing.T) {
	cfg := DefaultHiworksConfig()
	if !cfg.SafetyModePasteOnly {
		t.Fatalf("expected SafetyModePasteOnly=true")
	}
	if len(cfg.PlanRooms) != 3 {
		t.Fatalf("expected 3 default rooms, got %d", len(cfg.PlanRooms))
	}
	wantNames := []string{"xr방", "진료실", "입퇴원방"}
	for i, name := range wantNames {
		if cfg.PlanRooms[i].RoomName != name {
			t.Fatalf("room[%d] = %q, want %q", i, cfg.PlanRooms[i].RoomName, name)
		}
		if !cfg.PlanRooms[i].Enabled {
			t.Fatalf("room[%d] expected Enabled=true", i)
		}
	}
}

func TestHiworksConfigAPIRoundTripBackupAndValidation(t *testing.T) {
	tmpDir := t.TempDir()
	target := filepath.Join(tmpDir, "TonghapChart", "hiworks-config.json")
	hiworksConfigPathOverride = target
	defer func() { hiworksConfigPathOverride = "" }()

	// 1. Initial GET returns defaults when file doesn't exist.
	req1 := httptest.NewRequest(http.MethodGet, "/api/hiworks/config", nil)
	rec1 := httptest.NewRecorder()
	handleHiworksConfigAPI(rec1, req1)
	if rec1.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec1.Code)
	}
	var resp1 struct {
		OK     bool          `json:"ok"`
		Exists bool          `json:"exists"`
		Config HiworksConfig `json:"config"`
	}
	if err := json.Unmarshal(rec1.Body.Bytes(), &resp1); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if !resp1.OK || resp1.Exists || len(resp1.Config.PlanRooms) != 3 || !resp1.Config.SafetyModePasteOnly {
		t.Fatalf("unexpected initial GET: %+v", resp1)
	}

	// 2. POST with omitted booleans keeps default values; out-of-range ints are clamped.
	postBody := `{"config":{"input_box_bottom_offset_px":999,"send_delay_ms":10,"plan_rooms":[{"room_name":"xr방","keywords":"x-ray, xr"}]}}`
	req2 := httptest.NewRequest(http.MethodPost, "/api/hiworks/config", bytes.NewBufferString(postBody))
	rec2 := httptest.NewRecorder()
	handleHiworksConfigAPI(rec2, req2)
	if rec2.Code != http.StatusOK {
		t.Fatalf("expected 200 on POST, got %d (%s)", rec2.Code, rec2.Body.String())
	}
	var resp2 struct {
		OK     bool          `json:"ok"`
		Config HiworksConfig `json:"config"`
	}
	if err := json.Unmarshal(rec2.Body.Bytes(), &resp2); err != nil {
		t.Fatalf("unmarshal POST: %v", err)
	}
	if !resp2.Config.SafetyModePasteOnly || !resp2.Config.StrictProcessCheck {
		t.Fatalf("omitted safety/strict booleans should default to true: %+v", resp2.Config)
	}
	if resp2.Config.InputBoxBottomOffsetPx != 500 || resp2.Config.SendDelayMs != 50 {
		t.Fatalf("expected clamped offset=500, delay=50, got %+v", resp2.Config)
	}
	if len(resp2.Config.PlanRooms) != 1 || len(resp2.Config.PlanRooms[0].Keywords) != 2 {
		t.Fatalf("unexpected plan_rooms: %+v", resp2.Config.PlanRooms)
	}

	// 3. Second POST with explicit empty plan_rooms preserves [] and creates .bak.
	postBody2 := `{"config":{"safety_mode_paste_only":false,"plan_rooms":[]}}`
	req3 := httptest.NewRequest(http.MethodPost, "/api/hiworks/config", bytes.NewBufferString(postBody2))
	rec3 := httptest.NewRecorder()
	handleHiworksConfigAPI(rec3, req3)
	if rec3.Code != http.StatusOK {
		t.Fatalf("expected 200 on second POST, got %d", rec3.Code)
	}
	if _, err := os.Stat(target + ".bak"); err != nil {
		t.Fatalf("expected .bak file: %v", err)
	}
	var resp3 struct {
		Config HiworksConfig `json:"config"`
	}
	if err := json.Unmarshal(rec3.Body.Bytes(), &resp3); err != nil {
		t.Fatalf("unmarshal second POST: %v", err)
	}
	if resp3.Config.SafetyModePasteOnly {
		t.Fatalf("expected safety_mode_paste_only=false")
	}
	if resp3.Config.PlanRooms == nil || len(resp3.Config.PlanRooms) != 0 {
		t.Fatalf("expected explicit empty slice plan_rooms, got %#v", resp3.Config.PlanRooms)
	}

	// 4. Corrupt primary file -> recovers from .bak.
	if err := os.WriteFile(target, []byte("{broken"), 0o644); err != nil {
		t.Fatalf("corrupt primary: %v", err)
	}
	req4 := httptest.NewRequest(http.MethodGet, "/api/hiworks/config", nil)
	rec4 := httptest.NewRecorder()
	handleHiworksConfigAPI(rec4, req4)
	if rec4.Code != http.StatusOK {
		t.Fatalf("expected 200 from .bak recovery, got %d", rec4.Code)
	}
	var resp4 struct {
		Exists bool          `json:"exists"`
		Config HiworksConfig `json:"config"`
	}
	if err := json.Unmarshal(rec4.Body.Bytes(), &resp4); err != nil {
		t.Fatalf("unmarshal recovery: %v", err)
	}
	if !resp4.Exists || len(resp4.Config.PlanRooms) != 1 || resp4.Config.PlanRooms[0].RoomName != "xr방" {
		t.Fatalf("unexpected recovered config: %+v", resp4)
	}
}

func TestNormalizeAndFindChatWindow(t *testing.T) {
	if got := normalizeRoomTitle("  xr방 (3) [12]  "); got != "xr방" {
		t.Fatalf("normalizeRoomTitle = %q, want %q", got, "xr방")
	}

	cfg := DefaultHiworksConfig()
	sender := &HiworksSender{Config: cfg}
	windows := []WindowInfo{
		{HWND: 1, Title: "하이웍스 메신저", ProcessName: "Hiworks.exe"},
		{HWND: 2, Title: "진료실 공지사항", ProcessName: "Hiworks.exe"},
		{HWND: 3, Title: "진료실 (5)", ProcessName: "Hiworks.exe"},
		{HWND: 4, Title: "xr방", ProcessName: "notepad.exe"},
		{HWND: 5, Title: "입퇴원방 안내 [2]", ProcessName: "gabia-messenger.exe"},
	}

	// Exact match beats shorter/longer substring match after stripping unread counters.
	if w := sender.FindChatWindow("진료실", windows); w == nil || w.HWND != 3 {
		t.Fatalf("expected HWND 3 for 진료실, got %+v", w)
	}
	// Process name check filters out notepad.exe.
	if w := sender.FindChatWindow("xr방", windows); w != nil {
		t.Fatalf("expected nil for non-hiworks process, got %+v", w)
	}
	// Generic main title is excluded for normal room queries.
	if w := sender.FindChatWindow("하이웍스", windows); w == nil || w.HWND != 1 {
		t.Fatalf("expected exact generic title match HWND 1, got %+v", w)
	}
	if w := sender.FindChatWindow("메신저", windows); w != nil {
		t.Fatalf("expected nil when only generic main title matches substring, got %+v", w)
	}
	// Gabia process keyword matches substring.
	if w := sender.FindChatWindow("입퇴원방", windows); w == nil || w.HWND != 5 {
		t.Fatalf("expected HWND 5 for 입퇴원방, got %+v", w)
	}
}

func TestSendToRoomSafetyAndInstantModes(t *testing.T) {
	xrWin := WindowInfo{HWND: 10, Title: "xr방 (1)", ProcessName: "Hiworks.exe", IsMinimized: false, Rect: WindowRect{100, 100, 500, 700}}
	docWin := WindowInfo{HWND: 20, Title: "진료실", ProcessName: "Hiworks.exe", IsMinimized: true, Rect: WindowRect{100, 100, 500, 700}}

	// Safety mode: paste only, no Enter, clipboard restored.
	bSafe := &mockWindowBackend{
		windows:    []WindowInfo{xrWin},
		clipboard:  "ORIG",
		activateOK: true,
	}
	cfgSafe := DefaultHiworksConfig()
	cfgSafe.SafetyModePasteOnly = true
	sSafe := &HiworksSender{Config: cfgSafe, Backend: bSafe, Sleep: noopSleep}
	resSafe := sSafe.SendToRoom("xr방", "Plan line1\nline2", nil, true)
	if !resSafe.Success || resSafe.Status != "pasted_only" {
		t.Fatalf("unexpected safety result: %+v", resSafe)
	}
	if bSafe.ctrlVCount != 1 || bSafe.enterCount != 0 {
		t.Fatalf("expected ctrlV=1 enter=0, got %d/%d", bSafe.ctrlVCount, bSafe.enterCount)
	}
	if bSafe.clipboard != "ORIG" {
		t.Fatalf("clipboard not restored: %q", bSafe.clipboard)
	}
	if len(bSafe.clicks) != 1 || bSafe.clicks[0] != [2]int{300, 625} {
		t.Fatalf("unexpected click coords: %+v", bSafe.clicks)
	}

	// Instant mode: sends Enter and minimizes originally minimized window.
	bLive := &mockWindowBackend{
		windows:    []WindowInfo{docWin},
		clipboard:  "ORIG",
		activateOK: true,
	}
	cfgLive := DefaultHiworksConfig()
	cfgLive.SafetyModePasteOnly = false
	cfgLive.RestoreMinimizedAfterSend = true
	sLive := &HiworksSender{Config: cfgLive, Backend: bLive, Sleep: noopSleep}
	resLive := sLive.SendToRoom("진료실", "Plan A\nB", nil, true)
	if !resLive.Success || resLive.Status != "sent" {
		t.Fatalf("unexpected live result: %+v", resLive)
	}
	if bLive.ctrlVCount != 1 || bLive.enterCount != 1 {
		t.Fatalf("expected ctrlV=1 enter=1, got %d/%d", bLive.ctrlVCount, bLive.enterCount)
	}
	if len(bLive.minimized) != 1 || bLive.minimized[0] != 20 {
		t.Fatalf("expected window 20 restored to minimized, got %+v", bLive.minimized)
	}
	if len(bLive.setClipEvents) < 1 || bLive.setClipEvents[0] != "Plan A\r\nB" {
		t.Fatalf("expected CRLF message copied, got %+v", bLive.setClipEvents)
	}
}

func TestSendFocusVerificationAndBatchBehavior(t *testing.T) {
	xrWin := WindowInfo{HWND: 10, Title: "xr방", ProcessName: "Hiworks.exe", Rect: WindowRect{0, 0, 400, 600}}
	docWin := WindowInfo{HWND: 20, Title: "진료실", ProcessName: "Hiworks.exe", Rect: WindowRect{0, 0, 400, 600}}
	otherWin := WindowInfo{HWND: 99, Title: "Notepad", ProcessName: "notepad.exe", Rect: WindowRect{0, 0, 400, 600}}

	// 1st focus verification fails -> no click, paste, or enter.
	bFail1 := &mockWindowBackend{
		windows:    []WindowInfo{xrWin},
		fgSequence: []*WindowInfo{&otherWin},
		activateOK: true,
	}
	sFail1 := &HiworksSender{Config: DefaultHiworksConfig(), Backend: bFail1, Sleep: noopSleep}
	rFail1 := sFail1.SendToRoom("xr방", "hello", nil, true)
	if rFail1.Success || rFail1.Status != "verification_failed" {
		t.Fatalf("expected verification_failed on 1st check, got %+v", rFail1)
	}
	if len(bFail1.clicks) != 0 || bFail1.ctrlVCount != 0 || bFail1.enterCount != 0 {
		t.Fatalf("expected no input actions on 1st check failure")
	}

	// Post-click focus verification fails BEFORE Ctrl+V -> no paste, no enter, clipboard restored.
	bFailPostClick := &mockWindowBackend{
		windows:    []WindowInfo{xrWin, docWin},
		fgSequence: []*WindowInfo{&xrWin, &otherWin},
		clipboard:  "ORIG",
		activateOK: true,
	}
	cfgLive := DefaultHiworksConfig()
	cfgLive.SafetyModePasteOnly = false
	sFailPostClick := &HiworksSender{Config: cfgLive, Backend: bFailPostClick, Sleep: noopSleep}
	resPostClick := sFailPostClick.SendToMultipleRooms([]string{"xr방", "진료실"}, "hello", nil)
	if len(resPostClick) != 1 || resPostClick[0].Status != "verification_failed" {
		t.Fatalf("expected batch stop on post-click verification failure, got %+v", resPostClick)
	}
	if len(bFailPostClick.clicks) != 1 || bFailPostClick.ctrlVCount != 0 || bFailPostClick.enterCount != 0 {
		t.Fatalf("expected click=1 ctrlV=0 enter=0 on post-click abort, got click=%d ctrlV=%d enter=%d",
			len(bFailPostClick.clicks), bFailPostClick.ctrlVCount, bFailPostClick.enterCount)
	}
	if bFailPostClick.clipboard != "ORIG" {
		t.Fatalf("expected clipboard restored after post-click abort, got %q", bFailPostClick.clipboard)
	}

	// Pre-Enter focus verification fails after Ctrl+V -> stops batch immediately without Enter.
	bFail2 := &mockWindowBackend{
		windows:    []WindowInfo{xrWin, docWin},
		fgSequence: []*WindowInfo{&xrWin, &xrWin, &otherWin},
		activateOK: true,
	}
	sFail2 := &HiworksSender{Config: cfgLive, Backend: bFail2, Sleep: noopSleep}
	results := sFail2.SendToMultipleRooms([]string{"xr방", "진료실"}, "hello", nil)
	if len(results) != 1 || results[0].Status != "verification_failed" {
		t.Fatalf("expected batch stop on pre-Enter verification failure, got %+v", results)
	}
	if bFail2.ctrlVCount != 1 || bFail2.enterCount != 0 {
		t.Fatalf("expected ctrlV=1 enter=0 before abort, got %d/%d", bFail2.ctrlVCount, bFail2.enterCount)
	}

	// Missing room is skipped and batch continues to next open room.
	bSkip := &mockWindowBackend{
		windows:    []WindowInfo{docWin},
		clipboard:  "KEEP",
		activateOK: true,
	}
	sSkip := &HiworksSender{Config: DefaultHiworksConfig(), Backend: bSkip, Sleep: noopSleep}
	resSkip := sSkip.SendToMultipleRooms([]string{"미열림방", "진료실"}, "hello", nil)
	if len(resSkip) != 2 || resSkip[0].Status != "window_not_found" || resSkip[1].Status != "pasted_only" {
		t.Fatalf("unexpected skip results: %+v", resSkip)
	}
	if bSkip.clipboard != "KEEP" {
		t.Fatalf("batch clipboard not restored: %q", bSkip.clipboard)
	}
}

func TestSendInputFailuresAndInvalidRect(t *testing.T) {
	xrWin := WindowInfo{HWND: 10, Title: "xr방", ProcessName: "Hiworks.exe", Rect: WindowRect{0, 0, 400, 600}}
	zeroRectWin := WindowInfo{HWND: 11, Title: "xr방", ProcessName: "Hiworks.exe", Rect: WindowRect{0, 0, 0, 0}}

	// Invalid window rect -> error before clicking or touching clipboard.
	bZero := &mockWindowBackend{windows: []WindowInfo{zeroRectWin}, clipboard: "KEEP", activateOK: true}
	sZero := &HiworksSender{Config: DefaultHiworksConfig(), Backend: bZero, Sleep: noopSleep}
	rZero := sZero.SendToRoom("xr방", "hello", nil, true)
	if rZero.Success || rZero.Status != "error" {
		t.Fatalf("expected error on invalid rect, got %+v", rZero)
	}
	if len(bZero.clicks) != 0 || bZero.getClipCount != 0 || len(bZero.setClipEvents) != 0 {
		t.Fatalf("expected no click or clipboard touch on invalid rect")
	}

	// ClickPoint fails -> error, no Ctrl+V, clipboard untouched.
	bClickFail := &mockWindowBackend{windows: []WindowInfo{xrWin}, clipboard: "KEEP", activateOK: true, failClick: true}
	sClickFail := &HiworksSender{Config: DefaultHiworksConfig(), Backend: bClickFail, Sleep: noopSleep}
	rClickFail := sClickFail.SendToRoom("xr방", "hello", nil, true)
	if rClickFail.Success || rClickFail.Status != "error" {
		t.Fatalf("expected error on ClickPoint failure, got %+v", rClickFail)
	}
	if bClickFail.ctrlVCount != 0 || bClickFail.getClipCount != 0 || len(bClickFail.setClipEvents) != 0 {
		t.Fatalf("expected no paste or clipboard touch on ClickPoint failure")
	}

	// SendCtrlV fails -> error instead of pasted_only/sent.
	bCtrlVFail := &mockWindowBackend{windows: []WindowInfo{xrWin}, clipboard: "KEEP", activateOK: true, failCtrlV: true}
	sCtrlVFail := &HiworksSender{Config: DefaultHiworksConfig(), Backend: bCtrlVFail, Sleep: noopSleep}
	rCtrlVFail := sCtrlVFail.SendToRoom("xr방", "hello", nil, true)
	if rCtrlVFail.Success || rCtrlVFail.Status != "error" {
		t.Fatalf("expected error on SendCtrlV failure, got %+v", rCtrlVFail)
	}
	if bCtrlVFail.enterCount != 0 || bCtrlVFail.clipboard != "KEEP" {
		t.Fatalf("expected enter=0 and clipboard restored, got enter=%d clip=%q", bCtrlVFail.enterCount, bCtrlVFail.clipboard)
	}

	// SendEnter fails -> error instead of sent.
	cfgLive := DefaultHiworksConfig()
	cfgLive.SafetyModePasteOnly = false
	bEnterFail := &mockWindowBackend{windows: []WindowInfo{xrWin}, clipboard: "KEEP", activateOK: true, failEnter: true}
	sEnterFail := &HiworksSender{Config: cfgLive, Backend: bEnterFail, Sleep: noopSleep}
	rEnterFail := sEnterFail.SendToRoom("xr방", "hello", nil, true)
	if rEnterFail.Success || rEnterFail.Status != "error" {
		t.Fatalf("expected error on SendEnter failure, got %+v", rEnterFail)
	}
	if bEnterFail.ctrlVCount != 1 || bEnterFail.enterCount != 0 {
		t.Fatalf("expected ctrlV=1 enter=0, got %d/%d", bEnterFail.ctrlVCount, bEnterFail.enterCount)
	}
}

func TestRoomBoundaryAndDeduplication(t *testing.T) {
	cfg := DefaultHiworksConfig()
	sender := &HiworksSender{Config: cfg}

	// "치료실" must NOT match mid-word "물리치료실".
	windows := []WindowInfo{
		{HWND: 1, Title: "물리치료실", ProcessName: "Hiworks.exe", Rect: WindowRect{0, 0, 400, 600}},
	}
	if w := sender.FindChatWindow("치료실", windows); w != nil {
		t.Fatalf("expected nil for mid-word match 물리치료실, got %+v", w)
	}
	if titleMatchesRoom("물리치료실", "치료실") {
		t.Fatalf("titleMatchesRoom should reject mid-word match")
	}

	// Boundary-prefixed titles MUST match.
	boundaryTitles := []string{
		"[본원] 치료실",
		"본원-치료실",
		"[치료실] 공지",
		"(치료실)",
		"부서:치료실",
		"본원/치료실",
		"물리치료실 - 치료실",
	}
	for _, title := range boundaryTitles {
		if !titleMatchesRoom(title, "치료실") {
			t.Fatalf("expected titleMatchesRoom(%q, %q) = true", title, "치료실")
		}
		if w := sender.FindChatWindow("치료실", []WindowInfo{{HWND: 2, Title: title, ProcessName: "Hiworks.exe"}}); w == nil {
			t.Fatalf("expected FindChatWindow to match %q", title)
		}
	}

	// Deduplicate duplicate room names AND distinct room names resolving to the same HWND.
	sharedWin := WindowInfo{HWND: 50, Title: "진료실 공지사항", ProcessName: "Hiworks.exe", Rect: WindowRect{0, 0, 400, 600}}
	b := &mockWindowBackend{
		windows:    []WindowInfo{sharedWin},
		clipboard:  "ORIG",
		activateOK: true,
	}
	s := &HiworksSender{Config: cfg, Backend: b, Sleep: noopSleep}
	res := s.SendToMultipleRooms([]string{"진료실", "진료실 (2)", "진료실 공지사항"}, "hello", nil)
	if len(res) != 1 || res[0].Status != "pasted_only" {
		t.Fatalf("expected deduplicated single send result, got %+v", res)
	}
	if b.ctrlVCount != 1 {
		t.Fatalf("expected ctrlVCount=1 after HWND dedup, got %d", b.ctrlVCount)
	}
}

func TestClipboardUntouchedOnNotFoundAndClearedWhenEmpty(t *testing.T) {
	// 1. All rooms not found -> clipboard is never read, written, or cleared.
	bNone := &mockWindowBackend{
		windows:    []WindowInfo{},
		clipboard:  "USER_DATA",
		activateOK: true,
	}
	sNone := &HiworksSender{Config: DefaultHiworksConfig(), Backend: bNone, Sleep: noopSleep}
	resNone := sNone.SendToMultipleRooms([]string{"없는방1", "없는방2"}, "patient plan", nil)
	if len(resNone) != 2 || resNone[0].Status != "window_not_found" || resNone[1].Status != "window_not_found" {
		t.Fatalf("unexpected not-found results: %+v", resNone)
	}
	if bNone.getClipCount != 0 || len(bNone.setClipEvents) != 0 || bNone.clearClipCount != 0 || bNone.clipboard != "USER_DATA" {
		t.Fatalf("clipboard should be completely untouched: get=%d set=%v clear=%d val=%q",
			bNone.getClipCount, bNone.setClipEvents, bNone.clearClipCount, bNone.clipboard)
	}

	// 2. Prior clipboard was empty -> ClearClipboard called after send so PHI is not left behind.
	xrWin := WindowInfo{HWND: 10, Title: "xr방", ProcessName: "Hiworks.exe", Rect: WindowRect{0, 0, 400, 600}}
	bEmpty := &mockWindowBackend{
		windows:    []WindowInfo{xrWin},
		clipboard:  "",
		activateOK: true,
	}
	sEmpty := &HiworksSender{Config: DefaultHiworksConfig(), Backend: bEmpty, Sleep: noopSleep}
	resEmpty := sEmpty.SendToMultipleRooms([]string{"xr방"}, "patient plan PHI", nil)
	if len(resEmpty) != 1 || resEmpty[0].Status != "pasted_only" {
		t.Fatalf("unexpected result: %+v", resEmpty)
	}
	if bEmpty.clearClipCount != 1 || bEmpty.clipboard != "" {
		t.Fatalf("expected ClearClipboard called once and clipboard empty, got clear=%d val=%q",
			bEmpty.clearClipCount, bEmpty.clipboard)
	}
}

func TestHiworksWindowsAndSendHTTPHandlers(t *testing.T) {
	tmpDir := t.TempDir()
	hiworksConfigPathOverride = filepath.Join(tmpDir, "hiworks-config.json")
	defer func() { hiworksConfigPathOverride = "" }()

	backend := &mockWindowBackend{
		windows: []WindowInfo{
			{HWND: 1, Title: "xr방", ProcessName: "Hiworks.exe", Rect: WindowRect{0, 0, 400, 600}},
			{HWND: 2, Title: "Other App", ProcessName: "chrome.exe", Rect: WindowRect{0, 0, 400, 600}},
		},
		clipboard:  "ORIG",
		activateOK: true,
	}

	winHandler := makeHiworksWindowsHandler(backend)
	recFiltered := httptest.NewRecorder()
	winHandler(recFiltered, httptest.NewRequest(http.MethodGet, "/api/hiworks/windows", nil))
	var winResp struct {
		OK      bool         `json:"ok"`
		Windows []WindowInfo `json:"windows"`
	}
	if err := json.Unmarshal(recFiltered.Body.Bytes(), &winResp); err != nil {
		t.Fatalf("unmarshal windows: %v", err)
	}
	if !winResp.OK || len(winResp.Windows) != 1 {
		t.Fatalf("expected 1 filtered window, got %+v", winResp)
	}

	recAll := httptest.NewRecorder()
	winHandler(recAll, httptest.NewRequest(http.MethodGet, "/api/hiworks/windows?all=1", nil))
	if err := json.Unmarshal(recAll.Body.Bytes(), &winResp); err != nil {
		t.Fatalf("unmarshal all windows: %v", err)
	}
	if len(winResp.Windows) != 2 {
		t.Fatalf("expected 2 total windows, got %+v", winResp)
	}

	beforeCalled := false
	afterCalled := false
	afterPasteOnly := false
	afterAnyActivated := false
	sendHandler := makeHiworksSendHandler(
		backend,
		func(_ bool) { beforeCalled = true },
		func(pasteOnly bool, anyActivated bool) {
			afterCalled = true
			afterPasteOnly = pasteOnly
			afterAnyActivated = anyActivated
		},
	)
	req := httptest.NewRequest(
		http.MethodPost,
		"/api/hiworks/send",
		bytes.NewBufferString(`{"rooms":["xr방","xr방"],"message":"Plan test","safety_mode_override":false}`),
	)
	rec := httptest.NewRecorder()
	sendHandler(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 on send, got %d (%s)", rec.Code, rec.Body.String())
	}
	var sendResp struct {
		OK        bool         `json:"ok"`
		PasteOnly bool         `json:"paste_only"`
		Results   []SendResult `json:"results"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &sendResp); err != nil {
		t.Fatalf("unmarshal send: %v", err)
	}
	if !sendResp.OK || sendResp.PasteOnly || len(sendResp.Results) != 1 || sendResp.Results[0].Status != "sent" {
		t.Fatalf("unexpected send response: %+v", sendResp)
	}
	if !beforeCalled || !afterCalled || afterPasteOnly || !afterAnyActivated {
		t.Fatalf("expected hooks called with pasteOnly=false anyActivated=true, got before=%v after=%v pasteOnly=%v anyActivated=%v",
			beforeCalled, afterCalled, afterPasteOnly, afterAnyActivated)
	}

	// Safety mode when no window is found -> afterSend receives pasteOnly=true, anyActivated=false (so TopMost is restored).
	afterCalled = false
	afterPasteOnly = false
	afterAnyActivated = true
	reqNotFound := httptest.NewRequest(
		http.MethodPost,
		"/api/hiworks/send",
		bytes.NewBufferString(`{"rooms":["미열림방"],"message":"Plan test","safety_mode_override":true}`),
	)
	recNotFound := httptest.NewRecorder()
	sendHandler(recNotFound, reqNotFound)
	if recNotFound.Code != http.StatusOK {
		t.Fatalf("expected 200 on not-found send, got %d", recNotFound.Code)
	}
	if !afterCalled || !afterPasteOnly || afterAnyActivated {
		t.Fatalf("expected afterSend(pasteOnly=true, anyActivated=false), got called=%v pasteOnly=%v anyActivated=%v",
			afterCalled, afterPasteOnly, afterAnyActivated)
	}

	// Oversized request body returns 413.
	huge := make([]byte, 600*1024)
	for i := range huge {
		huge[i] = 'a'
	}
	reqHuge := httptest.NewRequest(
		http.MethodPost,
		"/api/hiworks/send",
		bytes.NewBufferString(`{"rooms":["xr방"],"message":"`+string(huge)+`"}`),
	)
	recHuge := httptest.NewRecorder()
	sendHandler(recHuge, reqHuge)
	if recHuge.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("expected 413 on oversized send payload, got %d", recHuge.Code)
	}
}
