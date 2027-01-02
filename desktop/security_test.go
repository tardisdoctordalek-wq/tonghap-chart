package main

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestGenerateAPIToken(t *testing.T) {
	t1, err := generateAPIToken()
	if err != nil {
		t.Fatalf("generateAPIToken error: %v", err)
	}
	t2, err := generateAPIToken()
	if err != nil {
		t.Fatalf("generateAPIToken second call error: %v", err)
	}
	if len(t1) != 64 || len(t2) != 64 {
		t.Fatalf("expected 64-char hex tokens, got %d and %d", len(t1), len(t2))
	}
	if t1 == t2 {
		t.Fatalf("expected unique tokens")
	}
}

func TestWithAPISecurityMiddleware(t *testing.T) {
	const (
		token  = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
		origin = "http://127.0.0.1:47391"
	)

	called := 0
	inner := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called++
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"ok":true}`))
	})
	handler := withAPISecurity(token, origin, inner)

	cases := []struct {
		name        string
		method      string
		token       string
		origin      string
		contentType string
		wantCode    int
		wantCalled  bool
	}{
		{
			name:     "missing token",
			method:   http.MethodGet,
			wantCode: http.StatusForbidden,
		},
		{
			name:     "wrong token",
			method:   http.MethodGet,
			token:    "wrong-token",
			wantCode: http.StatusForbidden,
		},
		{
			name:     "wrong origin",
			method:   http.MethodGet,
			token:    token,
			origin:   "https://evil.example",
			wantCode: http.StatusForbidden,
		},
		{
			name:     "null origin rejected",
			method:   http.MethodGet,
			token:    token,
			origin:   "null",
			wantCode: http.StatusForbidden,
		},
		{
			name:       "valid GET without origin",
			method:     http.MethodGet,
			token:      token,
			wantCode:   http.StatusOK,
			wantCalled: true,
		},
		{
			name:       "valid GET with matching origin",
			method:     http.MethodGet,
			token:      token,
			origin:     origin,
			wantCode:   http.StatusOK,
			wantCalled: true,
		},
		{
			name:     "POST missing content-type",
			method:   http.MethodPost,
			token:    token,
			origin:   origin,
			wantCode: http.StatusUnsupportedMediaType,
		},
		{
			name:        "POST text/plain rejected",
			method:      http.MethodPost,
			token:       token,
			origin:      origin,
			contentType: "text/plain",
			wantCode:    http.StatusUnsupportedMediaType,
		},
		{
			name:        "POST spoofed application/jsonp rejected",
			method:      http.MethodPost,
			token:       token,
			origin:      origin,
			contentType: "application/jsonp",
			wantCode:    http.StatusUnsupportedMediaType,
		},
		{
			name:        "POST application/json allowed",
			method:      http.MethodPost,
			token:       token,
			origin:      origin,
			contentType: "application/json",
			wantCode:    http.StatusOK,
			wantCalled:  true,
		},
		{
			name:        "POST application/json with charset allowed",
			method:      http.MethodPost,
			token:       token,
			origin:      origin,
			contentType: "Application/JSON; charset=utf-8",
			wantCode:    http.StatusOK,
			wantCalled:  true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			called = 0
			req := httptest.NewRequest(tc.method, "/api/test", bytes.NewBufferString(`{}`))
			if tc.token != "" {
				req.Header.Set("X-Tonghap-Token", tc.token)
			}
			if tc.origin != "" {
				req.Header.Set("Origin", tc.origin)
			}
			if tc.contentType != "" {
				req.Header.Set("Content-Type", tc.contentType)
			}
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)
			if rec.Code != tc.wantCode {
				t.Fatalf("status = %d, want %d (body=%q)", rec.Code, tc.wantCode, rec.Body.String())
			}
			if tc.wantCalled && called != 1 {
				t.Fatalf("expected inner handler called once, got %d", called)
			}
			if !tc.wantCalled && called != 0 {
				t.Fatalf("expected inner handler not called, got %d", called)
			}
		})
	}
}

func TestValidateAllowedExternalURL(t *testing.T) {
	allowed := []string{
		"https://github.com/tardisdoctordalek-wq/tonghap-chart",
		"https://github.com/tardisdoctordalek-wq/tonghap-chart/",
		"https://github.com/tardisdoctordalek-wq/tonghap-chart/releases/latest",
		"https://github.com/tardisdoctordalek-wq/tonghap-chart/releases/tag/v8.31",
		"https://GITHUB.COM/tardisdoctordalek-wq/tonghap-chart/releases",
	}
	for _, raw := range allowed {
		got, err := validateAllowedExternalURL(raw)
		if err != nil {
			t.Fatalf("expected allowed URL %q, got error: %v", raw, err)
		}
		if got == "" {
			t.Fatalf("expected non-empty normalized URL for %q", raw)
		}
	}

	rejected := []string{
		"",
		"http://github.com/tardisdoctordalek-wq/tonghap-chart/releases",
		"https://evil.com/tardisdoctordalek-wq/tonghap-chart/releases",
		"https://github.com/other-user/tonghap-chart/releases",
		"https://github.com/tardisdoctordalek-wq/other-repo",
		"https://github.com/tardisdoctordalek-wq/tonghap-chart-evil/releases",
		"https://github.com/tardisdoctordalek-wq/tonghap-chart/../other-repo",
		"https://github.com/tardisdoctordalek-wq/tonghap-chart/releases/../../other-repo",
		"https://github.com/tardisdoctordalek-wq/tonghap-chart/%2e%2e/other-repo",
		`https://github.com/tardisdoctordalek-wq/tonghap-chart\..\other-repo`,
		"https://user@github.com/tardisdoctordalek-wq/tonghap-chart/releases",
		"https://github.com:443/tardisdoctordalek-wq/tonghap-chart/releases",
		"file:///C:/Windows/System32/calc.exe",
	}
	for _, raw := range rejected {
		if got, err := validateAllowedExternalURL(raw); err == nil {
			t.Fatalf("expected rejected URL %q, but got allowed %q", raw, got)
		}
	}
}
