package main

import (
	"context"
	"encoding/json"
	"errors"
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
	bloomServers            []*client.Bloomfilter
	mu                      sync.RWMutex
	useMultipleBloomServers bool
)

const (
	bloomServerPort    = "8020"
	internalDNSSuffix  = ".internal"
	maxRequestBodySize = 1 << 20 // 1 MB
	maxFieldLength     = 1024    // Max length for key/subject fields
)

func init() {
	useMultipleBloomServers = os.Getenv("BLOOM_MULTIPLE") == "true"
	updateBloomServers()
	if useMultipleBloomServers {
		go periodicUpdate()
	}
}

func updateBloomServers() {
	if useMultipleBloomServers {
		serviceName := os.Getenv("KRAKEND_SERVICE_NAME")
		if serviceName == "" {
			slog.Error("KRAKEND_SERVICE_NAME environment variable is not set")
			os.Exit(1)
		}

		fullDNSName := serviceName + internalDNSSuffix
		ips, err := net.LookupIP(fullDNSName)
		if err != nil {
			slog.Error("failed to lookup IPs", "dns_name", fullDNSName, "error", err)
			return
		}

		var servers []*client.Bloomfilter
		for _, ip := range ips {
			if ip.To4() == nil { // This checks if it's an IPv6 address
				serverAddress := net.JoinHostPort(ip.String(), bloomServerPort)
				bf, err := client.New(serverAddress)
				if err != nil {
					slog.Error("failed to connect to bloom server", "address", serverAddress, "error", err)
					continue
				}
				servers = append(servers, bf)
			}
		}

		mu.Lock()
		bloomServers = servers
		mu.Unlock()

		slog.Info("updated bloom servers", "count", len(servers))
	} else {
		bloomServer := os.Getenv("BLOOM_SERVER")
		if bloomServer == "" {
			slog.Error("BLOOM_SERVER environment variable is not set")
			os.Exit(1)
		}

		bf, err := client.New(bloomServer)
		if err != nil {
			slog.Error("failed to connect to bloom server", "address", bloomServer, "error", err)
			os.Exit(1)
		}

		mu.Lock()
		bloomServers = []*client.Bloomfilter{bf}
		mu.Unlock()

		slog.Info("using bloom server", "address", bloomServer)
	}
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
	w.WriteHeader(http.StatusOK)
	w.Write([]byte(`{"status": 200, "message": "OK"}`))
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
	mux := http.NewServeMux()
	mux.HandleFunc("GET /", StatusHandler)
	mux.HandleFunc("POST /check", CheckHandler)
	mux.HandleFunc("POST /add", AddHandler)
	srv := &http.Server{
		Addr:         ":8080",
		Handler:      mux,
		ReadTimeout:  5 * time.Second,
		WriteTimeout: 10 * time.Second,
		IdleTimeout:  120 * time.Second,
	}

	// Start server in a goroutine
	go func() {
		slog.Info("starting server", "port", 8080)
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			slog.Error("server error", "error", err)
			os.Exit(1)
		}
	}()

	// Wait for interrupt signal
	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	<-quit

	slog.Info("shutting down server...")

	// Give outstanding requests 30 seconds to complete
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	if err := srv.Shutdown(ctx); err != nil {
		slog.Error("server forced to shutdown", "error", err)
		os.Exit(1)
	}

	slog.Info("server stopped gracefully")
}
