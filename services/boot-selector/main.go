package main

import (
	"bytes"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"io"
	"log"
	"math/big"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	defaultOS       = "none"
	grubEnvPath     = "/boot/grubenv"
	grubEnvSize     = 1024
	defaultTTL      = "3600"
	statePath       = "/state/selection.json"
	tokenPath       = "/run/secrets/write_token"
	maxExpiryDigits = 4300 // Integer limit of the previous Python implementation.
)

type selection struct {
	OS          string   `json:"os"`
	ExpiresAtNS *big.Int `json:"expires_at_ns"`
}

type bootSelector struct {
	statePath string
	token     []byte
	wake      *wakeClient
	mu        sync.Mutex
	nextWake  time.Time
}

func validOS(choice string) bool {
	return choice == defaultOS || choice == "windows" || choice == "arch" || choice == "debian"
}

func (s *bootSelector) currentOS() (string, error) {
	data, err := os.ReadFile(s.statePath)
	if errors.Is(err, os.ErrNotExist) {
		return defaultOS, nil
	}
	if err != nil {
		return "", err
	}

	var saved selection
	if err := json.Unmarshal(data, &saved); err != nil || !validOS(saved.OS) || saved.ExpiresAtNS == nil {
		return defaultOS, nil
	}
	if saved.ExpiresAtNS.Cmp(big.NewInt(time.Now().UnixNano())) <= 0 {
		return defaultOS, nil
	}
	return saved.OS, nil
}

func (s *bootSelector) saveChoice(saved selection) error {
	data, err := json.Marshal(saved)
	if err != nil {
		return err
	}
	return s.saveState(append(data, '\n'))
}

func (s *bootSelector) saveState(data []byte) error {
	file, err := os.CreateTemp(filepath.Dir(s.statePath), ".selection-*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())

	_, writeErr := file.Write(data)
	closeErr := file.Close()
	if writeErr != nil {
		return writeErr
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(file.Name(), s.statePath)
}

func (s *bootSelector) authorized(r *http.Request) bool {
	headers := r.Header.Values("Authorization")
	if len(headers) != 1 {
		return false
	}
	parts := strings.Fields(headers[0])
	return len(parts) == 2 && strings.EqualFold(parts[0], "Bearer") &&
		subtle.ConstantTimeCompare([]byte(parts[1]), s.token) == 1
}

func parseChoice(query, fallbackTTL string) (selection, string) {
	// Semicolons are ordinary query characters in the previous API.
	options, err := url.ParseQuery(strings.ReplaceAll(query, ";", "%3B"))
	if err != nil || (query != "" && len(options) != strings.Count(query, "&")+1) {
		return selection{}, "Invalid parameters"
	}
	for key, values := range options {
		if (key != "os" && key != "ttl") || len(values) != 1 {
			return selection{}, "Invalid parameters"
		}
	}

	choice := options.Get("os")
	if !validOS(choice) {
		return selection{}, "Invalid os"
	}
	ttlText := fallbackTTL
	if options.Has("ttl") {
		ttlText = options.Get("ttl")
	}
	if len(ttlText) > maxExpiryDigits || strings.Trim(ttlText, "0123456789") != "" {
		return selection{}, "Invalid ttl"
	}
	ttl, ok := new(big.Int).SetString(ttlText, 10)
	if !ok || ttl.Sign() <= 0 {
		return selection{}, "Invalid ttl"
	}
	expires := new(big.Int).Mul(ttl, big.NewInt(int64(time.Second)))
	expires.Add(expires, big.NewInt(time.Now().UnixNano()))
	if len(expires.String()) > maxExpiryDigits {
		return selection{}, "Invalid ttl"
	}

	return selection{OS: choice, ExpiresAtNS: expires}, ""
}

func (s *bootSelector) setChoice(query string) (int, string) {
	saved, invalid := parseChoice(query, defaultTTL)
	if invalid != "" {
		return http.StatusBadRequest, invalid
	}
	if err := s.saveChoice(saved); err != nil {
		return stateError(err)
	}
	return http.StatusNoContent, ""
}

func (s *bootSelector) wakeRequest(r *http.Request) (int, string) {
	if r.Method != http.MethodPost {
		return http.StatusMethodNotAllowed, "Use POST"
	}
	if !s.authorized(r) {
		return http.StatusUnauthorized, "Unauthorized"
	}
	wanted, invalid := parseChoice(r.URL.RawQuery, defaultWakeTTL)
	if invalid != "" {
		return http.StatusBadRequest, invalid
	}
	if s.wake == nil {
		return http.StatusServiceUnavailable, "Wake relay unavailable"
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if time.Now().Before(s.nextWake) {
		return http.StatusTooManyRequests, "Wake cooldown active"
	}
	previous, err := os.ReadFile(s.statePath)
	existed := err == nil
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return stateError(err)
	}
	if err := s.saveChoice(wanted); err != nil {
		return stateError(err)
	}
	s.nextWake = time.Now().Add(wakeCooldown)
	if err := s.wake.send(); err != nil {
		log.Printf("Wake relay did not confirm UDP send: %v", err)
		if existed {
			err = s.saveState(previous)
		} else {
			err = os.Remove(s.statePath)
			if errors.Is(err, os.ErrNotExist) {
				err = nil
			}
		}
		if err != nil {
			return stateError(err)
		}
		return http.StatusBadGateway, "Wake packet send not confirmed"
	}
	result, _ := json.Marshal(struct {
		Status string `json:"status"`
		OS     string `json:"os"`
	}{"sent", wanted.OS})
	return http.StatusAccepted, string(result)
}

func grubEnvBlock(choice string) string {
	entry := "# GRUB Environment Block\nboot_selector_choice=" + choice + "\n"
	return entry + strings.Repeat("#", grubEnvSize-len(entry))
}

func stateError(err error) (int, string) {
	log.Printf("Cannot access selection file: %v", err)
	return http.StatusInternalServerError, "Selection unavailable"
}

func (s *bootSelector) respond(r *http.Request) (int, string) {
	path := r.URL.EscapedPath()
	if path == wakePath {
		return s.wakeRequest(r)
	}
	switch r.Method {
	case http.MethodGet, http.MethodPut, http.MethodDelete:
	default:
		return http.StatusNotImplemented, "Unsupported method"
	}
	if path != "/boot" && !(r.Method == http.MethodGet && path == grubEnvPath) {
		return http.StatusNotFound, "Not found"
	}

	if r.Method == http.MethodGet {
		choice, err := s.currentOS()
		if err != nil {
			return stateError(err)
		}
		if path == grubEnvPath {
			return http.StatusOK, grubEnvBlock(choice)
		}
		return http.StatusOK, choice
	}
	if !s.authorized(r) {
		return http.StatusUnauthorized, "Unauthorized"
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if r.Method == http.MethodPut {
		return s.setChoice(r.URL.RawQuery)
	}
	if err := os.Remove(s.statePath); err != nil && !errors.Is(err, os.ErrNotExist) {
		return stateError(err)
	}
	return http.StatusNoContent, ""
}

func (s *bootSelector) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	status, body := s.respond(r)
	w.Header().Set("Cache-Control", "no-store")
	if status == http.StatusUnauthorized {
		w.Header().Set("WWW-Authenticate", "Bearer")
	}
	if r.URL.EscapedPath() == wakePath {
		if status == http.StatusMethodNotAllowed {
			w.Header().Set("Allow", "POST")
		}
		if status == http.StatusTooManyRequests {
			w.Header().Set("Retry-After", strconv.Itoa(int(wakeCooldown/time.Second)))
		}
	}
	if status != http.StatusNoContent {
		contentType := "text/plain; charset=us-ascii"
		if status == http.StatusOK && r.URL.EscapedPath() == grubEnvPath {
			contentType = "application/octet-stream"
		}
		if status == http.StatusAccepted && r.URL.EscapedPath() == wakePath {
			contentType = "application/json"
		}
		w.Header().Set("Content-Type", contentType)
		w.Header().Set("Content-Length", strconv.Itoa(len(body)))
	}
	w.WriteHeader(status)
	if body != "" {
		io.WriteString(w, body)
	}

	peer, _, _ := net.SplitHostPort(r.RemoteAddr)
	log.Printf("%s %s %s %d", peer, r.Method, r.URL.EscapedPath(), status)
}

func main() {
	if len(os.Args) == 2 && os.Args[1] == "--wol-relay" {
		log.Fatal(runWakeRelay())
	}
	wake, err := wakeConfig()
	if err != nil {
		log.Fatal(err)
	}
	token, err := os.ReadFile(tokenPath)
	if err != nil {
		log.Fatal(err)
	}
	token = bytes.TrimSpace(token)
	if len(token) == 0 {
		log.Fatal("write_token is empty")
	}

	server := http.Server{
		Addr:                         "0.0.0.0:8080",
		Handler:                      &bootSelector{statePath: statePath, token: token, wake: wake},
		DisableGeneralOptionsHandler: true,
		ReadTimeout:                  5 * time.Second,
		WriteTimeout:                 5 * time.Second,
		IdleTimeout:                  5 * time.Second,
		MaxHeaderBytes:               64 << 10,
	}
	log.Fatal(server.ListenAndServe())
}
