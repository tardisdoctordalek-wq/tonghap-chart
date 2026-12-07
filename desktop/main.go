//go:build windows

package main

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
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

func main() {
	enableDpiAwareness()

	ln, err := startLocalListener()
	if err != nil {
		showErrorBox("통합차트 실행 오류", "로컬 서버를 시작할 수 없습니다:\n"+err.Error())
		return
	}

	var (
		wvMu sync.RWMutex
		wv   webview2.WebView
	)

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

	mux.HandleFunc("/api/copy-rtf", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		var req struct {
			RTF   string `json:"rtf"`
			HTML  string `json:"html"`
			Plain string `json:"plain"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		if err := setClipboardTable(req.RTF, req.HTML, req.Plain); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true}`))
	})

	mux.HandleFunc("/api/copy-text", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		var req struct {
			Plain string `json:"plain"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		if err := setClipboardText(req.Plain); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true}`))
	})

	mux.HandleFunc("/api/always-on-top", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		var req struct {
			Enabled bool `json:"enabled"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		wvMu.RLock()
		cur := wv
		wvMu.RUnlock()
		if cur != nil {
			enabled := req.Enabled
			cur.Dispatch(func() {
				setWindowTopMost(uintptr(cur.Window()), enabled)
			})
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true}`))
	})

	mux.HandleFunc("/api/open-url", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		var req struct {
			URL string `json:"url"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		if err := openExternalURL(req.URL); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true}`))
	})

	mux.HandleFunc("/api/cc-presets", handleCCPresetsAPI)

	srv := &http.Server{Handler: mux}
	go func() {
		_ = srv.Serve(ln)
	}()
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = srv.Shutdown(ctx)
	}()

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
	defer w.Destroy()

	wvMu.Lock()
	wv = w
	wvMu.Unlock()

	w.Init("window.__TONGHAP_DESKTOP__=true;")
	w.Navigate("http://" + ln.Addr().String() + "/")
	w.Run()
}
