//go:build windows

package main

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	webview2 "github.com/jchv/go-webview2"
)

var titleRe = regexp.MustCompile(`(?is)<title>(.*?)</title>`)

func extractTitle(html []byte) string {
	m := titleRe.FindSubmatch(html)
	if len(m) >= 2 {
		t := strings.TrimSpace(string(m[1]))
		if t != "" {
			return t
		}
	}
	return "통합차트"
}

func startLocalListener() (net.Listener, error) {
	// Use a stable localhost port so localStorage (doctorName, theme) persists across launches.
	if ln, err := net.Listen("tcp", "127.0.0.1:47391"); err == nil {
		return ln, nil
	}
	return net.Listen("tcp", "127.0.0.1:0")
}

func decodeJSONBody(w http.ResponseWriter, r *http.Request, limitBytes int64, dst any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, limitBytes)
	if err := json.NewDecoder(r.Body).Decode(dst); err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			http.Error(w, "request body too large", http.StatusRequestEntityTooLarge)
			return false
		}
		http.Error(w, "bad request", http.StatusBadRequest)
		return false
	}
	return true
}

func main() {
	enableDpiAwareness()

	apiToken, err := generateAPIToken()
	if err != nil {
		showErrorBox("통합차트 실행 오류", "보안 토큰을 생성할 수 없습니다:\n"+err.Error())
		return
	}

	ln, err := startLocalListener()
	if err != nil {
		showErrorBox("통합차트 실행 오류", "로컬 서버를 시작할 수 없습니다:\n"+err.Error())
		return
	}

	expectedOrigin := "http://" + ln.Addr().String()
	wrapAPI := func(h http.HandlerFunc) http.Handler {
		return withAPISecurity(apiToken, expectedOrigin, h)
	}

	var (
		wvMu               sync.RWMutex
		wv                 webview2.WebView
		alwaysOnTopMu      sync.RWMutex
		alwaysOnTopEnabled bool
	)

	dispatchSync := func(cur webview2.WebView, fn func()) {
		if cur == nil {
			return
		}
		done := make(chan struct{})
		cur.Dispatch(func() {
			defer close(done)
			fn()
		})
		select {
		case <-done:
		case <-time.After(500 * time.Millisecond):
		}
	}

	winBackend := &Win32WindowBackend{}

	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write(embeddedChartHTML)
	})

	mux.Handle("/api/copy-rtf", wrapAPI(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		var req struct {
			RTF   string `json:"rtf"`
			HTML  string `json:"html"`
			Plain string `json:"plain"`
		}
		if !decodeJSONBody(w, r, 2*1024*1024, &req) {
			return
		}
		if err := setClipboardTable(req.RTF, req.HTML, req.Plain); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))

	mux.Handle("/api/copy-text", wrapAPI(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		var req struct {
			Plain string `json:"plain"`
		}
		if !decodeJSONBody(w, r, 2*1024*1024, &req) {
			return
		}
		if err := setClipboardText(req.Plain); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))

	mux.Handle("/api/always-on-top", wrapAPI(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		var req struct {
			Enabled bool `json:"enabled"`
		}
		if !decodeJSONBody(w, r, 64*1024, &req) {
			return
		}
		alwaysOnTopMu.Lock()
		alwaysOnTopEnabled = req.Enabled
		alwaysOnTopMu.Unlock()

		wvMu.RLock()
		cur := wv
		if cur != nil {
			enabled := req.Enabled
			cur.Dispatch(func() {
				setWindowTopMost(uintptr(cur.Window()), enabled)
			})
		}
		wvMu.RUnlock()
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))

	mux.Handle("/api/open-url", wrapAPI(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		var req struct {
			URL string `json:"url"`
		}
		if !decodeJSONBody(w, r, 64*1024, &req) {
			return
		}
		if err := openExternalURL(req.URL); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))

	mux.Handle("/api/cc-presets", wrapAPI(handleCCPresetsAPI))

	beforeHiworksSend := func(_ bool) {
		wvMu.RLock()
		cur := wv
		wvMu.RUnlock()
		alwaysOnTopMu.RLock()
		topOn := alwaysOnTopEnabled
		alwaysOnTopMu.RUnlock()
		if cur != nil && topOn {
			dispatchSync(cur, func() {
				setWindowTopMost(uintptr(cur.Window()), false)
			})
		}
	}

	afterHiworksSend := func(pasteOnly bool, anyActivated bool) {
		if pasteOnly && anyActivated {
			// Safety mode: leave focus on Hiworks chat window so user can press Enter directly.
			return
		}
		wvMu.RLock()
		cur := wv
		wvMu.RUnlock()
		if cur == nil {
			return
		}
		alwaysOnTopMu.RLock()
		topOn := alwaysOnTopEnabled
		alwaysOnTopMu.RUnlock()
		var appHwnd uintptr
		dispatchSync(cur, func() {
			appHwnd = uintptr(cur.Window())
			if topOn {
				setWindowTopMost(appHwnd, true)
			}
		})
		if !pasteOnly && appHwnd != 0 {
			winBackend.ActivateWindow(uint64(appHwnd))
		}
	}

	mux.Handle("/api/hiworks/config", wrapAPI(handleHiworksConfigAPI))
	mux.Handle("/api/hiworks/windows", wrapAPI(makeHiworksWindowsHandler(winBackend)))
	mux.Handle("/api/hiworks/send", wrapAPI(makeHiworksSendHandler(winBackend, beforeHiworksSend, afterHiworksSend)))

	srv := &http.Server{
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
	}
	go func() {
		_ = srv.Serve(ln)
	}()

	var shutdownOnce sync.Once
	shutdownServer := func() {
		shutdownOnce.Do(func() {
			wvMu.Lock()
			wv = nil
			wvMu.Unlock()
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			_ = srv.Shutdown(ctx)
		})
	}
	defer shutdownServer()

	dataPath := ""
	if localAppData := os.Getenv("LOCALAPPDATA"); localAppData != "" {
		dataPath = filepath.Join(localAppData, "TonghapChart")
	}

	windowTitle := extractTitle(embeddedChartHTML)
	w := webview2.NewWithOptions(webview2.WebViewOptions{
		Debug:     false,
		AutoFocus: true,
		DataPath:  dataPath,
		WindowOptions: webview2.WindowOptions{
			Title:  windowTitle,
			Width:  900,
			Height: 920,
			IconId: 1,
			Center: true,
		},
	})
	if w == nil {
		showErrorBox(
			"통합차트 실행 오류",
			"Microsoft Edge WebView2 런타임을 초기화할 수 없습니다.\nWindows 업데이트 또는 Microsoft Edge WebView2 런타임 설치 후 다시 실행해 주세요.",
		)
		return
	}
	defer func() {
		shutdownServer()
		w.Destroy()
	}()

	wvMu.Lock()
	wv = w
	wvMu.Unlock()

	w.Init("window.__TONGHAP_DESKTOP__=true;window.__TONGHAP_TOKEN__=" + strconv.Quote(apiToken) + ";")
	w.Navigate(expectedOrigin + "/")
	w.Run()
	shutdownServer()
}
