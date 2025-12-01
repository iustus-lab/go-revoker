package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

// ============================================================================
// Discovery Tests
// ============================================================================

func TestNewStaticDiscovery(t *testing.T) {
	tests := []struct {
		name        string
		servers     string
		wantErr     bool
		wantCount   int
		errContains string
	}{
		{
			name:      "single server",
			servers:   "localhost:8020",
			wantErr:   false,
			wantCount: 1,
		},
		{
			name:      "multiple servers",
			servers:   "server1:8020,server2:8020,server3:8020",
			wantErr:   false,
			wantCount: 3,
		},
		{
			name:      "servers with spaces",
			servers:   " server1:8020 , server2:8020 ",
			wantErr:   false,
			wantCount: 2,
		},
		{
			name:        "empty string",
			servers:     "",
			wantErr:     true,
			errContains: "BLOOM_SERVERS is required",
		},
		{
			name:        "only commas and spaces",
			servers:     " , , ",
			wantErr:     true,
			errContains: "at least one server address",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			discovery, err := NewStaticDiscovery(tt.servers)

			if tt.wantErr {
				if err == nil {
					t.Error("expected error, got nil")
				} else if tt.errContains != "" && !strings.Contains(err.Error(), tt.errContains) {
					t.Errorf("error %q should contain %q", err.Error(), tt.errContains)
				}
				return
			}

			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}

			addrs, err := discovery.Discover()
			if err != nil {
				t.Fatalf("Discover() error: %v", err)
			}

			if len(addrs) != tt.wantCount {
				t.Errorf("got %d servers, want %d", len(addrs), tt.wantCount)
			}

			if discovery.SupportsRefresh() {
				t.Error("StaticDiscovery should not support refresh")
			}
		})
	}
}

func TestNewDNSDiscovery(t *testing.T) {
	tests := []struct {
		name        string
		dnsName     string
		port        string
		wantErr     bool
		wantPort    string
		errContains string
	}{
		{
			name:     "valid dns name with port",
			dnsName:  "krakend.internal",
			port:     "9000",
			wantErr:  false,
			wantPort: "9000",
		},
		{
			name:     "valid dns name without port (default)",
			dnsName:  "krakend.internal",
			port:     "",
			wantErr:  false,
			wantPort: "8020",
		},
		{
			name:        "empty dns name",
			dnsName:     "",
			port:        "8020",
			wantErr:     true,
			errContains: "BLOOM_DNS_NAME is required",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			discovery, err := NewDNSDiscovery(tt.dnsName, tt.port)

			if tt.wantErr {
				if err == nil {
					t.Error("expected error, got nil")
				} else if tt.errContains != "" && !strings.Contains(err.Error(), tt.errContains) {
					t.Errorf("error %q should contain %q", err.Error(), tt.errContains)
				}
				return
			}

			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}

			if discovery.Port != tt.wantPort {
				t.Errorf("got port %q, want %q", discovery.Port, tt.wantPort)
			}

			if !discovery.SupportsRefresh() {
				t.Error("DNSDiscovery should support refresh")
			}
		})
	}
}

// ============================================================================
// Config Tests
// ============================================================================

func TestLoadConfig(t *testing.T) {
	// Save original env vars
	origPort := os.Getenv("PORT")
	origDiscovery := os.Getenv("BLOOM_DISCOVERY")
	origServers := os.Getenv("BLOOM_SERVERS")
	origDNSName := os.Getenv("BLOOM_DNS_NAME")
	origDNSPort := os.Getenv("BLOOM_DNS_PORT")

	// Restore after test
	defer func() {
		os.Setenv("PORT", origPort)
		os.Setenv("BLOOM_DISCOVERY", origDiscovery)
		os.Setenv("BLOOM_SERVERS", origServers)
		os.Setenv("BLOOM_DNS_NAME", origDNSName)
		os.Setenv("BLOOM_DNS_PORT", origDNSPort)
	}()

	tests := []struct {
		name        string
		envVars     map[string]string
		wantErr     bool
		wantPort    string
		errContains string
	}{
		{
			name: "static discovery with servers",
			envVars: map[string]string{
				"BLOOM_DISCOVERY": "static",
				"BLOOM_SERVERS":   "localhost:8020",
			},
			wantErr:  false,
			wantPort: "8080",
		},
		{
			name: "static discovery with custom port",
			envVars: map[string]string{
				"PORT":            "3000",
				"BLOOM_DISCOVERY": "static",
				"BLOOM_SERVERS":   "localhost:8020",
			},
			wantErr:  false,
			wantPort: "3000",
		},
		{
			name: "dns discovery",
			envVars: map[string]string{
				"BLOOM_DISCOVERY": "dns",
				"BLOOM_DNS_NAME":  "krakend.internal",
			},
			wantErr:  false,
			wantPort: "8080",
		},
		{
			name: "static discovery missing servers",
			envVars: map[string]string{
				"BLOOM_DISCOVERY": "static",
				"BLOOM_SERVERS":   "",
			},
			wantErr:     true,
			errContains: "BLOOM_SERVERS is required",
		},
		{
			name: "dns discovery missing dns name",
			envVars: map[string]string{
				"BLOOM_DISCOVERY": "dns",
				"BLOOM_DNS_NAME":  "",
			},
			wantErr:     true,
			errContains: "BLOOM_DNS_NAME is required",
		},
		{
			name: "unknown discovery type",
			envVars: map[string]string{
				"BLOOM_DISCOVERY": "consul",
			},
			wantErr:     true,
			errContains: "unknown BLOOM_DISCOVERY type",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Clear env vars
			os.Unsetenv("PORT")
			os.Unsetenv("BLOOM_DISCOVERY")
			os.Unsetenv("BLOOM_SERVERS")
			os.Unsetenv("BLOOM_DNS_NAME")
			os.Unsetenv("BLOOM_DNS_PORT")

			// Set test env vars
			for k, v := range tt.envVars {
				os.Setenv(k, v)
			}

			cfg, err := LoadConfig()

			if tt.wantErr {
				if err == nil {
					t.Error("expected error, got nil")
				} else if tt.errContains != "" && !strings.Contains(err.Error(), tt.errContains) {
					t.Errorf("error %q should contain %q", err.Error(), tt.errContains)
				}
				return
			}

			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}

			if cfg.Port != tt.wantPort {
				t.Errorf("got port %q, want %q", cfg.Port, tt.wantPort)
			}
		})
	}
}

func TestGetEnvOrDefault(t *testing.T) {
	// Save and restore
	origValue := os.Getenv("TEST_ENV_VAR")
	defer os.Setenv("TEST_ENV_VAR", origValue)

	tests := []struct {
		name         string
		key          string
		defaultValue string
		envValue     string
		setEnv       bool
		want         string
	}{
		{
			name:         "env var set",
			key:          "TEST_ENV_VAR",
			defaultValue: "default",
			envValue:     "custom",
			setEnv:       true,
			want:         "custom",
		},
		{
			name:         "env var not set",
			key:          "TEST_ENV_VAR",
			defaultValue: "default",
			envValue:     "",
			setEnv:       false,
			want:         "default",
		},
		{
			name:         "env var empty string",
			key:          "TEST_ENV_VAR",
			defaultValue: "default",
			envValue:     "",
			setEnv:       true,
			want:         "default",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if tt.setEnv {
				os.Setenv(tt.key, tt.envValue)
			} else {
				os.Unsetenv(tt.key)
			}

			got := getEnvOrDefault(tt.key, tt.defaultValue)
			if got != tt.want {
				t.Errorf("got %q, want %q", got, tt.want)
			}
		})
	}
}

// ============================================================================
// RevokeRequest Validation Tests
// ============================================================================

func TestRevokeRequestValidate(t *testing.T) {
	tests := []struct {
		name        string
		req         RevokeRequest
		wantErr     bool
		errContains string
	}{
		{
			name:    "valid request",
			req:     RevokeRequest{Key: "jti", Subject: "abc123"},
			wantErr: false,
		},
		{
			name:    "valid request with whitespace",
			req:     RevokeRequest{Key: "  jti  ", Subject: "  abc123  "},
			wantErr: false,
		},
		{
			name:        "empty key",
			req:         RevokeRequest{Key: "", Subject: "abc123"},
			wantErr:     true,
			errContains: "key is required",
		},
		{
			name:        "whitespace only key",
			req:         RevokeRequest{Key: "   ", Subject: "abc123"},
			wantErr:     true,
			errContains: "key is required",
		},
		{
			name:        "empty subject",
			req:         RevokeRequest{Key: "jti", Subject: ""},
			wantErr:     true,
			errContains: "subject is required",
		},
		{
			name:        "whitespace only subject",
			req:         RevokeRequest{Key: "jti", Subject: "   "},
			wantErr:     true,
			errContains: "subject is required",
		},
		{
			name:        "key exceeds max length",
			req:         RevokeRequest{Key: strings.Repeat("a", maxFieldLength+1), Subject: "abc123"},
			wantErr:     true,
			errContains: "key exceeds maximum length",
		},
		{
			name:        "subject exceeds max length",
			req:         RevokeRequest{Key: "jti", Subject: strings.Repeat("a", maxFieldLength+1)},
			wantErr:     true,
			errContains: "subject exceeds maximum length",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.req.Validate()

			if tt.wantErr {
				if err == nil {
					t.Error("expected error, got nil")
				} else if tt.errContains != "" && !strings.Contains(err.Error(), tt.errContains) {
					t.Errorf("error %q should contain %q", err.Error(), tt.errContains)
				}
				return
			}

			if err != nil {
				t.Errorf("unexpected error: %v", err)
			}
		})
	}
}

// ============================================================================
// Handler Tests
// ============================================================================

func TestStatusHandler(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	w := httptest.NewRecorder()

	StatusHandler(w, req)

	resp := w.Result()
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Errorf("got status %d, want %d", resp.StatusCode, http.StatusOK)
	}

	if ct := resp.Header.Get("Content-Type"); ct != "application/json" {
		t.Errorf("got Content-Type %q, want %q", ct, "application/json")
	}

	var result map[string]interface{}
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		t.Fatalf("failed to decode response: %v", err)
	}

	if status, ok := result["status"].(float64); !ok || int(status) != 200 {
		t.Errorf("got status %v, want 200", result["status"])
	}

	if message, ok := result["message"].(string); !ok || message != "OK" {
		t.Errorf("got message %v, want OK", result["message"])
	}

	if _, ok := result["version"].(string); !ok {
		t.Error("expected version field in response")
	}
}

func TestHealthHandler_NoServers(t *testing.T) {
	// Ensure no bloom servers are configured
	mu.Lock()
	originalServers := bloomServers
	bloomServers = nil
	mu.Unlock()

	defer func() {
		mu.Lock()
		bloomServers = originalServers
		mu.Unlock()
	}()

	req := httptest.NewRequest(http.MethodGet, "/_health", nil)
	w := httptest.NewRecorder()

	HealthHandler(w, req)

	resp := w.Result()
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusServiceUnavailable {
		t.Errorf("got status %d, want %d", resp.StatusCode, http.StatusServiceUnavailable)
	}

	var result map[string]interface{}
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		t.Fatalf("failed to decode response: %v", err)
	}

	if message, ok := result["message"].(string); !ok || message != "no bloom servers available" {
		t.Errorf("got message %v, want 'no bloom servers available'", result["message"])
	}
}

func TestCheckHandler_InvalidJSON(t *testing.T) {
	req := httptest.NewRequest(http.MethodPost, "/check", strings.NewReader("not valid json"))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()

	CheckHandler(w, req)

	resp := w.Result()
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusBadRequest {
		t.Errorf("got status %d, want %d", resp.StatusCode, http.StatusBadRequest)
	}
}

func TestCheckHandler_ValidationError(t *testing.T) {
	tests := []struct {
		name    string
		payload RevokeRequest
	}{
		{
			name:    "empty key",
			payload: RevokeRequest{Key: "", Subject: "abc123"},
		},
		{
			name:    "empty subject",
			payload: RevokeRequest{Key: "jti", Subject: ""},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			body, _ := json.Marshal(tt.payload)
			req := httptest.NewRequest(http.MethodPost, "/check", bytes.NewReader(body))
			req.Header.Set("Content-Type", "application/json")
			w := httptest.NewRecorder()

			CheckHandler(w, req)

			resp := w.Result()
			defer resp.Body.Close()

			if resp.StatusCode != http.StatusBadRequest {
				t.Errorf("got status %d, want %d", resp.StatusCode, http.StatusBadRequest)
			}
		})
	}
}

func TestAddHandler_InvalidJSON(t *testing.T) {
	req := httptest.NewRequest(http.MethodPost, "/add", strings.NewReader("not valid json"))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()

	AddHandler(w, req)

	resp := w.Result()
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusBadRequest {
		t.Errorf("got status %d, want %d", resp.StatusCode, http.StatusBadRequest)
	}
}

func TestAddHandler_ValidationError(t *testing.T) {
	tests := []struct {
		name    string
		payload RevokeRequest
	}{
		{
			name:    "empty key",
			payload: RevokeRequest{Key: "", Subject: "abc123"},
		},
		{
			name:    "empty subject",
			payload: RevokeRequest{Key: "jti", Subject: ""},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			body, _ := json.Marshal(tt.payload)
			req := httptest.NewRequest(http.MethodPost, "/add", bytes.NewReader(body))
			req.Header.Set("Content-Type", "application/json")
			w := httptest.NewRecorder()

			AddHandler(w, req)

			resp := w.Result()
			defer resp.Body.Close()

			if resp.StatusCode != http.StatusBadRequest {
				t.Errorf("got status %d, want %d", resp.StatusCode, http.StatusBadRequest)
			}
		})
	}
}

func TestAddHandler_Success_NoServers(t *testing.T) {
	// With no bloom servers, the handler should still return success
	mu.Lock()
	originalServers := bloomServers
	bloomServers = nil
	mu.Unlock()

	defer func() {
		mu.Lock()
		bloomServers = originalServers
		mu.Unlock()
	}()

	payload := RevokeRequest{Key: "jti", Subject: "abc123"}
	body, _ := json.Marshal(payload)
	req := httptest.NewRequest(http.MethodPost, "/add", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()

	AddHandler(w, req)

	resp := w.Result()
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusCreated {
		t.Errorf("got status %d, want %d", resp.StatusCode, http.StatusCreated)
	}
}

func TestCheckHandler_Success_NoServers(t *testing.T) {
	// With no bloom servers, the handler should return exists: false
	mu.Lock()
	originalServers := bloomServers
	bloomServers = nil
	mu.Unlock()

	defer func() {
		mu.Lock()
		bloomServers = originalServers
		mu.Unlock()
	}()

	payload := RevokeRequest{Key: "jti", Subject: "abc123"}
	body, _ := json.Marshal(payload)
	req := httptest.NewRequest(http.MethodPost, "/check", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()

	CheckHandler(w, req)

	resp := w.Result()
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Errorf("got status %d, want %d", resp.StatusCode, http.StatusOK)
	}

	var result check
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		t.Fatalf("failed to decode response: %v", err)
	}

	if result.Exists {
		t.Error("expected exists to be false with no servers")
	}

	if result.Subject != "jti-abc123" {
		t.Errorf("got subject %q, want %q", result.Subject, "jti-abc123")
	}
}

// ============================================================================
// Request Body Size Limit Tests
// ============================================================================

func TestCheckHandler_BodyTooLarge(t *testing.T) {
	largeBody := strings.Repeat("x", maxRequestBodySize+1)
	req := httptest.NewRequest(http.MethodPost, "/check", strings.NewReader(largeBody))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()

	CheckHandler(w, req)

	resp := w.Result()
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusBadRequest {
		t.Errorf("got status %d, want %d", resp.StatusCode, http.StatusBadRequest)
	}
}

func TestAddHandler_BodyTooLarge(t *testing.T) {
	largeBody := strings.Repeat("x", maxRequestBodySize+1)
	req := httptest.NewRequest(http.MethodPost, "/add", strings.NewReader(largeBody))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()

	AddHandler(w, req)

	resp := w.Result()
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusBadRequest {
		t.Errorf("got status %d, want %d", resp.StatusCode, http.StatusBadRequest)
	}
}

// ============================================================================
// Benchmark Tests
// ============================================================================

func BenchmarkStatusHandler(b *testing.B) {
	req := httptest.NewRequest(http.MethodGet, "/", nil)

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		w := httptest.NewRecorder()
		StatusHandler(w, req)
	}
}

func BenchmarkRevokeRequestValidate(b *testing.B) {
	req := RevokeRequest{Key: "jti", Subject: "abc123"}

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		reqCopy := req
		_ = reqCopy.Validate()
	}
}

func BenchmarkStaticDiscovery(b *testing.B) {
	discovery, _ := NewStaticDiscovery("server1:8020,server2:8020,server3:8020")

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_, _ = discovery.Discover()
	}
}
