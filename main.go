package main

import (
	"encoding/json"
	"log"
	"net"
	"net/http"
	"os"
	"sync"
	"time"

	"github.com/gorilla/mux"
	"github.com/krakendio/bloomfilter/v2/rpc/client"
)

type RevokeRequest struct {
	Key string `json:"key"`
	Subject string `json:"subject"`
}

type check struct {
	Status int `json:"status"`
	Subject string `json:"subject"`
	Exists bool `json:"exists"`
}

var (
	bloomServers 	[]*client.Bloomfilter
	mu 						sync.RWMutex
	isProduction 	bool
)

const (
	productionBloomPort = "8020"
	internalDNSSuffix = ".internal"
)

func init() {
	isProduction = os.Getenv("ENVIRONMENT") == "production"
	updateBloomServers()
	if isProduction {
    go periodicUpdate()
  }
}

func updateBloomServers() {
  if isProduction {
    updateProductionBloomServers()
  } else {
    updateDevBloomServer()
  }
}

func updateProductionBloomServers() {
  appName := os.Getenv("GATEWAY_APP_NAME")
  if appName == "" {
    log.Fatal("GATEWAY_APP_NAME environment variable is not set")
  }

  fullDNSName := appName + internalDNSSuffix
  ips, err := net.LookupIP(fullDNSName)
  if err != nil {
    log.Printf("Error looking up IPs for %s: %v", fullDNSName, err)
    return
  }

  var servers []*client.Bloomfilter
  for _, ip := range ips {
    if ip.To4() == nil { // This checks if it's an IPv6 address
      serverAddress := net.JoinHostPort(ip.String(), productionBloomPort)
      bf, err := client.New(serverAddress)
      if err != nil {
        log.Printf("Error connecting to bloom server %s: %v", serverAddress, err)
        continue
      }
      servers = append(servers, bf)
    }
  }

  mu.Lock()
  bloomServers = servers
  mu.Unlock()

  log.Printf("Updated bloom servers: %v", servers)
}

func updateDevBloomServer() {
  devBloomServer := os.Getenv("BLOOM_SERVER")
  if devBloomServer == "" {
    log.Fatal("BLOOM_SERVER environment variable is not set")
  }

  bf, err := client.New(devBloomServer)
  if err != nil {
    log.Fatalf("Error connecting to dev bloom server %s: %v", devBloomServer, err)
  }

  mu.Lock()
  bloomServers = []*client.Bloomfilter{bf}
  mu.Unlock()

  log.Printf("Using dev bloom server: %s", devBloomServer)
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
  var req RevokeRequest
  if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
    http.Error(w, err.Error(), http.StatusBadRequest)
    return
  }

  subject := req.Key + "-" + req.Subject
  exists := false

  clients := getBloomClients()
  for _, c := range clients {
    e, err := c.Check([]byte(subject))
    if err != nil {
      log.Printf("Error checking bloom filter: %v", err)
      continue
    }
    if e {
      exists = true
      break
    }
  }

  w.Header().Set("Content-Type", "application/json")
  json.NewEncoder(w).Encode(check{
    Status:  http.StatusOK,
    Subject: subject,
    Exists:  exists,
  })
}

func AddHandler(w http.ResponseWriter, r *http.Request) {
  var req RevokeRequest
  if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
    http.Error(w, err.Error(), http.StatusBadRequest)
    return
  }

  subject := req.Key + "-" + req.Subject
  clients := getBloomClients()

  var wg sync.WaitGroup
  for _, c := range clients {
    wg.Add(1)
    go func(c *client.Bloomfilter) {
      defer wg.Done()
      if err := c.Add([]byte(subject)); err != nil {
        log.Printf("Error adding to bloom filter: %v", err)
      }
    }(c)
  }
  wg.Wait()

  log.Println("Added:", subject)
  w.Header().Set("Content-Type", "application/json")
  w.WriteHeader(http.StatusCreated)
  w.Write([]byte(`{"status": 201, "message": "Added"}`))
}

func main() {
	r := mux.NewRouter()
	r.HandleFunc("/", StatusHandler).Methods("GET")
	r.HandleFunc("/check", CheckHandler).Methods("POST")
	r.HandleFunc("/add", AddHandler).Methods("POST")
	srv := &http.Server{
		Addr: ":3005",
		Handler: r,
	}
	log.Println("Starting Revoker on port 3005")
	log.Fatal(srv.ListenAndServe())
}
