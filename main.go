package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/krakendio/bloomfilter/v2/rpc/client"
)

// version is set at build time via ldflags
// Example: go build -ldflags "-X main.version=v1.0.0"
var version = "dev"

// BloomServerDiscovery defines the interface for discovering bloom server addresses
type BloomServerDiscovery interface {
	// Discover returns a list of bloom server addresses
	Discover() ([]string, error)
	// SupportsRefresh indicates if this discovery method supports periodic refresh
	SupportsRefresh() bool
}

// StaticDiscovery returns a fixed list of bloom server addresses
type StaticDiscovery struct {
	Servers []string
}

func NewStaticDiscovery(servers string) (*StaticDiscovery, error) {
	if servers == "" {
		return nil, errors.New("BLOOM_SERVERS is required for static discovery")
	}

	var addrs []string
	for _, s := range strings.Split(servers, ",") {
		addr := strings.TrimSpace(s)
		if addr != "" {
			addrs = append(addrs, addr)
		}
	}

	if len(addrs) == 0 {
		return nil, errors.New("BLOOM_SERVERS must contain at least one server address")
	}

	return &StaticDiscovery{Servers: addrs}, nil
}

func (s *StaticDiscovery) Discover() ([]string, error) {
	return s.Servers, nil
}

func (s *StaticDiscovery) SupportsRefresh() bool {
	return false
}

// DNSDiscovery discovers bloom servers via DNS lookup
type DNSDiscovery struct {
	DNSName string
	Port    string
}

func NewDNSDiscovery(dnsName, port string) (*DNSDiscovery, error) {
	if dnsName == "" {
		return nil, errors.New("BLOOM_DNS_NAME is required for DNS discovery")
	}
	if port == "" {
		port = "8020"
	}
	return &DNSDiscovery{DNSName: dnsName, Port: port}, nil
}

func (d *DNSDiscovery) Discover() ([]string, error) {
	ips, err := net.LookupIP(d.DNSName)
	if err != nil {
		return nil, fmt.Errorf("DNS lookup failed for %s: %w", d.DNSName, err)
	}

	var addrs []string
	for _, ip := range ips {
		addrs = append(addrs, net.JoinHostPort(ip.String(), d.Port))
	}

	if len(addrs) == 0 {
		return nil, fmt.Errorf("no IP addresses found for %s", d.DNSName)
	}

	return addrs, nil
}

func (d *DNSDiscovery) SupportsRefresh() bool {
	return true
}

type Config struct {
	Port      string
	Discovery BloomServerDiscovery
}

func LoadConfig() (*Config, error) {
	cfg := &Config{
		Port: getEnvOrDefault("PORT", "8080"),
	}

	discoveryType := getEnvOrDefault("BLOOM_DISCOVERY", "static")

	switch discoveryType {
	case "static":
		discovery, err := NewStaticDiscovery(os.Getenv("BLOOM_SERVERS"))
		if err != nil {
			return nil, err
		}
		cfg.Discovery = discovery

	case "dns":
		dnsName := os.Getenv("BLOOM_DNS_NAME")
		port := getEnvOrDefault("BLOOM_DNS_PORT", "8020")
		discovery, err := NewDNSDiscovery(dnsName, port)
		if err != nil {
			return nil, err
		}
		cfg.Discovery = discovery

	default:
		return nil, fmt.Errorf("unknown BLOOM_DISCOVERY type: %s (supported: static, dns)", discoveryType)
	}

	return cfg, nil
}

func getEnvOrDefault(key, defaultValue string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return defaultValue
}

type RevokeRequest struct {
	Key     string `json:"key"`
	Subject string `json:"subject"`
}

func (r *RevokeRequest) Validate() error {
	r.Key = strings.TrimSpace(r.Key)
	r.Subject = strings.TrimSpace(r.Subject)

	if r.Key == "" {
		return errors.New("key is required")
	}
	if r.Subject == "" {
		return errors.New("subject is required")
	}
	if len(r.Key) > maxFieldLength {
		return errors.New("key exceeds maximum length")
	}
	if len(r.Subject) > maxFieldLength {
		return errors.New("subject exceeds maximum length")
	}
	return nil
}

type check struct {
	Status int `json:"status"`
	Subject string `json:"subject"`
	Exists bool `json:"exists"`
}

var (
	bloomServers []*client.Bloomfilter
	mu           sync.RWMutex
	cfg          *Config
)

const (
	maxRequestBodySize = 1 << 20 // 1 MB
	maxFieldLength     = 1024    // Max length for key/subject fields
)

func initializeConfig() error {
	var err error
	cfg, err = LoadConfig()
	if err != nil {
		return err
	}

	updateBloomServers()
	if cfg.Discovery.SupportsRefresh() {
		go periodicUpdate()
	}
	return nil
}

func updateBloomServers() {
	addrs, err := cfg.Discovery.Discover()
	if err != nil {
		slog.Error("failed to discover bloom servers", "error", err)
		return
	}

	var servers []*client.Bloomfilter
	for _, addr := range addrs {
		bf, err := client.New(addr)
		if err != nil {
			slog.Error("failed to connect to bloom server", "address", addr, "error", err)
			continue
		}
		servers = append(servers, bf)
	}

	mu.Lock()
	bloomServers = servers
	mu.Unlock()

	slog.Info("updated bloom servers", "count", len(servers), "addresses", addrs)
}

func periodicUpdate() {
	ticker := time.NewTicker(5 * time.Minute)
	for range ticker.C {
		updateBloomServers()
	}
}

func getBloomClients() []*client.Bloomfilter {
	mu.RLock()
	defer mu.RUnlock()
	return bloomServers
}

func StatusHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	resp, err := json.Marshal(map[string]interface{}{
		"status":  200,
		"message": "OK",
		"version": version,
	})
	if err != nil {
		http.Error(w, "failed to encode response", http.StatusInternalServerError)
		return
	}
	w.WriteHeader(http.StatusOK)
	w.Write(resp)
}

func HealthHandler(w http.ResponseWriter, r *http.Request) {
	clients := getBloomClients()
	if len(clients) == 0 {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusServiceUnavailable)
		w.Write([]byte(`{"status": 503, "message": "no bloom servers available"}`))
		return
	}

	// Check connectivity to at least one bloom server
	healthy := false
	for _, c := range clients {
		if _, err := c.Check([]byte("health-check")); err == nil {
			healthy = true
			break
		}
	}

	w.Header().Set("Content-Type", "application/json")
	if !healthy {
		w.WriteHeader(http.StatusServiceUnavailable)
		w.Write([]byte(`{"status": 503, "message": "bloom servers unreachable"}`))
		return
	}

	resp, err := json.Marshal(map[string]interface{}{
		"status":  200,
		"message": "healthy",
		"version": version,
	})
	if err != nil {
		http.Error(w, "failed to encode response", http.StatusInternalServerError)
		return
	}
	w.WriteHeader(http.StatusOK)
	w.Write(resp)
}

func CheckHandler(w http.ResponseWriter, r *http.Request) {
  ctx := r.Context()

  r.Body = http.MaxBytesReader(w, r.Body, maxRequestBodySize)
  var req RevokeRequest
  if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
    http.Error(w, err.Error(), http.StatusBadRequest)
    return
  }

  if err := req.Validate(); err != nil {
    http.Error(w, err.Error(), http.StatusBadRequest)
    return
  }

  subject := req.Key + "-" + req.Subject
  exists := false

  clients := getBloomClients()
  for _, c := range clients {
    // Check if request was cancelled
    if ctx.Err() != nil {
      return
    }
    e, err := c.Check([]byte(subject))
    if err != nil {
      slog.Error("failed to check bloom filter", "error", err)
      continue
    }
    if e {
      exists = true
      break
    }
  }

  w.Header().Set("Content-Type", "application/json")
  resp, err := json.Marshal(check{
    Status:  http.StatusOK,
    Subject: subject,
    Exists:  exists,
  })
  if err != nil {
    http.Error(w, "failed to encode response", http.StatusInternalServerError)
    return
  }
  w.WriteHeader(http.StatusOK)
  w.Write(resp)
}

func AddHandler(w http.ResponseWriter, r *http.Request) {
  ctx := r.Context()

  r.Body = http.MaxBytesReader(w, r.Body, maxRequestBodySize)
  var req RevokeRequest
  if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
    http.Error(w, err.Error(), http.StatusBadRequest)
    return
  }

  if err := req.Validate(); err != nil {
    http.Error(w, err.Error(), http.StatusBadRequest)
    return
  }

  subject := req.Key + "-" + req.Subject
  clients := getBloomClients()

  var (
    wg   sync.WaitGroup
    mu   sync.Mutex
    errs []error
  )
  for _, c := range clients {
    wg.Add(1)
    go func(c *client.Bloomfilter) {
      defer wg.Done()
      // Check if request was cancelled
      if ctx.Err() != nil {
        return
      }
      if err := c.Add([]byte(subject)); err != nil {
        mu.Lock()
        errs = append(errs, err)
        mu.Unlock()
      }
    }(c)
  }
  wg.Wait()

  if err := errors.Join(errs...); err != nil {
    slog.Error("failed to add to some bloom filters", "subject", subject, "error", err)
  }

  slog.Info("added revocation", "subject", subject)
  w.Header().Set("Content-Type", "application/json")
  w.WriteHeader(http.StatusCreated)
  w.Write([]byte(`{"status": 201, "message": "Added"}`))
}

func main() {
	if err := initializeConfig(); err != nil {
		slog.Error("configuration error", "error", err)
		os.Exit(1)
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /", StatusHandler)
	mux.HandleFunc("GET /_health", HealthHandler)
	mux.HandleFunc("POST /check", CheckHandler)
	mux.HandleFunc("POST /add", AddHandler)
	srv := &http.Server{
		Addr:         ":" + cfg.Port,
		Handler:      mux,
		ReadTimeout:  5 * time.Second,
		WriteTimeout: 10 * time.Second,
		IdleTimeout:  120 * time.Second,
	}

	go func() {
		slog.Info("starting server", "port", cfg.Port)
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			slog.Error("server error", "error", err)
			os.Exit(1)
		}
	}()

	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	<-quit

	slog.Info("shutting down server...")

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	if err := srv.Shutdown(ctx); err != nil {
		slog.Error("server forced to shutdown", "error", err)
		os.Exit(1)
	}

	slog.Info("server stopped gracefully")
}
