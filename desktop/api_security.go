package main

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"mime"
	"net/http"
	"net/url"
	"path"
	"strings"
)

const allowedRepoPathPrefix = "/tardisdoctordalek-wq/tonghap-chart"

func generateAPIToken() (string, error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf), nil
}

func withAPISecurity(expectedToken, expectedOrigin string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		token := r.Header.Get("X-Tonghap-Token")
		if expectedToken == "" || subtle.ConstantTimeCompare([]byte(token), []byte(expectedToken)) != 1 {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}

		if origin := r.Header.Get("Origin"); origin != "" && origin != expectedOrigin {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}

		if r.Method == http.MethodPost {
			ct := strings.TrimSpace(r.Header.Get("Content-Type"))
			mediaType, _, err := mime.ParseMediaType(ct)
			if err != nil || !strings.EqualFold(mediaType, "application/json") {
				http.Error(w, "unsupported media type", http.StatusUnsupportedMediaType)
				return
			}
		}

		next.ServeHTTP(w, r)
	})
}

func validateAllowedExternalURL(rawURL string) (string, error) {
	if rawURL == "" {
		return "", errors.New("disallowed url")
	}
	if strings.Contains(rawURL, "..") || strings.Contains(rawURL, `\`) {
		return "", errors.New("disallowed url")
	}

	u, err := url.Parse(rawURL)
	if err != nil {
		return "", errors.New("disallowed url")
	}
	if u.Scheme != "https" || u.Opaque != "" || u.User != nil || !strings.EqualFold(u.Host, "github.com") {
		return "", errors.New("disallowed url")
	}
	if strings.Contains(u.Path, "..") || strings.Contains(u.Path, `\`) {
		return "", errors.New("disallowed url")
	}
	if u.RawPath != "" && (strings.Contains(u.RawPath, "..") || strings.Contains(u.RawPath, `\`)) {
		return "", errors.New("disallowed url")
	}

	cleaned := path.Clean(u.Path)
	if cleaned != allowedRepoPathPrefix && !strings.HasPrefix(cleaned, allowedRepoPathPrefix+"/") {
		return "", errors.New("disallowed url")
	}

	return u.String(), nil
}
