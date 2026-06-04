package main

import (
	"encoding/json"
	"log"
	"net/http"
	"os"
	"time"

	"zero-proxy/proxy"
)

type server struct {
	auth     *proxy.Auth
	detector *proxy.AnomalyDetector
	metrics  *proxy.MetricsHub
	blocker  *proxy.Blocker
}

func main() {
	cfg := config{
		listenAddr: getEnv("LISTEN_ADDR", ":9090"),
		targetURL:  getEnv("TARGET_URL", "http://localhost:8080"),
		jwtSecret:  getEnv("JWT_SECRET", "zero-trust-secret-2026"),
		demo:       getEnv("DEMO", "true") == "true",
	}

	s := &server{
		auth:     proxy.NewAuth(cfg.jwtSecret),
		detector: proxy.NewAnomalyDetector(),
		metrics:  proxy.NewMetricsHub(1000),
		blocker:  proxy.NewBlocker(),
	}

	mux := http.NewServeMux()

	mux.HandleFunc("/api/login", s.auth.LoginHandler)
	mux.HandleFunc("/api/admin/block", s.blockIP)
	mux.HandleFunc("/api/admin/unblock", s.unblockIP)
	mux.HandleFunc("/api/admin/blocked", s.listBlocked)
	mux.HandleFunc("/api/admin/route/disable", s.disableRoute)
	mux.HandleFunc("/api/admin/route/enable", s.enableRoute)
	mux.HandleFunc("/api/admin/routes", s.listRoutes)
	mux.HandleFunc("/events", s.metrics.SSEHandler)
	mux.HandleFunc("/api/metrics", s.metrics.SnapshotHandler)

	rp := proxy.NewReverseHandler(cfg.targetURL, s.auth, s.detector, s.metrics, s.blocker)
	mux.HandleFunc("/api/", rp.ServeHTTP)

	fs := http.FileServer(http.Dir("ui"))
	mux.Handle("/", fs)

	go s.metrics.Broadcast(1 * time.Second)

	if cfg.demo {
		go s.demoTraffic()
	}

	log.Printf("Zero-Trust Proxy listening on %s", cfg.listenAddr)
	log.Printf("Forwarding to backend: %s", cfg.targetURL)
	if err := http.ListenAndServe(cfg.listenAddr, cors(mux)); err != nil {
		log.Fatal(err)
	}
}

type config struct {
	listenAddr string
	targetURL  string
	jwtSecret  string
	demo       bool
}

func getEnv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func cors(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, DELETE, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Authorization, Content-Type")
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusOK)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func jsonError(msg string) []byte {
	b, _ := json.Marshal(map[string]string{"error": msg})
	return b
}

func (s *server) blockIP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, string(jsonError("POST required")), http.StatusMethodNotAllowed)
		return
	}
	var body struct{ IP string `json:"ip"` }
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.IP == "" {
		http.Error(w, string(jsonError("ip required")), http.StatusBadRequest)
		return
	}
	s.blocker.BlockIP(body.IP)
	s.metrics.RecordEvent(proxy.Event{Type: "block", IP: body.IP})
	json.NewEncoder(w).Encode(map[string]string{"status": "blocked", "ip": body.IP})
}

func (s *server) unblockIP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, string(jsonError("POST required")), http.StatusMethodNotAllowed)
		return
	}
	var body struct{ IP string `json:"ip"` }
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.IP == "" {
		http.Error(w, string(jsonError("ip required")), http.StatusBadRequest)
		return
	}
	s.blocker.UnblockIP(body.IP)
	s.metrics.RecordEvent(proxy.Event{Type: "unblock", IP: body.IP})
	json.NewEncoder(w).Encode(map[string]string{"status": "unblocked", "ip": body.IP})
}

func (s *server) listBlocked(w http.ResponseWriter, r *http.Request) {
	ips := s.blocker.ListBlocked()
	json.NewEncoder(w).Encode(map[string][]string{"blocked": ips})
}

func (s *server) disableRoute(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, string(jsonError("POST required")), http.StatusMethodNotAllowed)
		return
	}
	var body struct{ Route string `json:"route"` }
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Route == "" {
		http.Error(w, string(jsonError("route required")), http.StatusBadRequest)
		return
	}
	s.blocker.DisableRoute(body.Route)
	s.metrics.RecordEvent(proxy.Event{Type: "route_disable", Path: body.Route})
	json.NewEncoder(w).Encode(map[string]string{"status": "disabled", "route": body.Route})
}

func (s *server) enableRoute(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, string(jsonError("POST required")), http.StatusMethodNotAllowed)
		return
	}
	var body struct{ Route string `json:"route"` }
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Route == "" {
		http.Error(w, string(jsonError("route required")), http.StatusBadRequest)
		return
	}
	s.blocker.EnableRoute(body.Route)
	s.metrics.RecordEvent(proxy.Event{Type: "route_enable", Path: body.Route})
	json.NewEncoder(w).Encode(map[string]string{"status": "enabled", "route": body.Route})
}

func (s *server) listRoutes(w http.ResponseWriter, r *http.Request) {
	routes := s.blocker.ListRoutes()
	json.NewEncoder(w).Encode(map[string]map[string]bool{"routes": routes})
}

func (s *server) demoTraffic() {
	ips := []string{
		"103.102.166.0", "8.8.8.8", "1.1.1.1", "185.220.101.0",
		"91.121.89.0", "45.33.32.0", "104.16.0.0", "198.41.0.0",
		"192.0.0.0", "203.0.113.0", "198.51.100.0", "192.0.2.0",
	}
	paths := []string{
		"/api/users", "/api/orders", "/api/products", "/api/auth",
		"/api/payments", "/api/admin/config", "/api/data/export",
		"/api/graphql", "/api/v1/health", "/api/v2/users",
	}
	users := []string{"alice", "bob", "carol", "dave", "eve"}
	attackIPs := []string{"45.33.32.156", "91.121.89.34", "185.220.101.23"}

	tick := time.NewTicker(800 * time.Millisecond)
	defer tick.Stop()

	attackTick := time.NewTicker(3 * time.Second)
	defer attackTick.Stop()

	for {
		select {
		case <-tick.C:
			ip := ips[rng(len(ips))]
			path := paths[rng(len(paths))]
			user := users[rng(len(users))]
			code := []int{200, 200, 200, 201, 200, 200, 301, 200, 200, 404, 500}[rng(11)]
			score := rng(30)
			if score > 25 {
				code = []int{403, 429, 500}[rng(3)]
			}
			lat := 55.0 - float64(rng(11000))/100.0
			lng := -180.0 + float64(rng(36000))/100.0
			s.metrics.RecordRequest(ip, path, code, score, lat, lng, user)

		case <-attackTick.C:
			ip := attackIPs[rng(len(attackIPs))]
			path := "/api/" + []string{"admin", "config", "backup", "debug", "shell"}[rng(5)]
			score := 60 + rng(35)
			lat := 48.0 - float64(rng(2000))/100.0
			lng := 2.0 + float64(rng(1000))/100.0
			for i := 0; i < 5+rng(10); i++ {
				s.metrics.RecordRequest(ip, path, 403, score, lat, lng, "unknown")
				s.metrics.RecordAnomaly(ip, score, []string{"burst_detected", "suspicious_path", "high_frequency"})
			}
		}
	}
}

func rng(n int) int {
	return int(time.Now().UnixNano() % int64(n))
}
