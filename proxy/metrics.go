package proxy

import (
	"encoding/json"
	"fmt"
	"net/http"
	"sync"
	"sync/atomic"
	"time"
)

type Event struct {
	Type         string   `json:"type"`
	IP           string   `json:"ip,omitempty"`
	Path         string   `json:"path,omitempty"`
	StatusCode   int      `json:"statusCode,omitempty"`
	AnomalyScore int      `json:"anomalyScore,omitempty"`
	Lat          float64  `json:"lat,omitempty"`
	Lng          float64  `json:"lng,omitempty"`
	User         string   `json:"user,omitempty"`
	Timestamp    int64    `json:"timestamp"`
	Reasons      []string `json:"reasons,omitempty"`
}

type MetricsHub struct {
	mu          sync.RWMutex
	subscribers map[chan []byte]struct{}

	totalReqs   atomic.Int64
	blockedReqs atomic.Int64
	anomalyReqs atomic.Int64

	anomalies []Event
	log       []Event
	maxLog    int

	reqTimestamps []time.Time
}

func NewMetricsHub(maxLog int) *MetricsHub {
	return &MetricsHub{
		subscribers: make(map[chan []byte]struct{}),
		maxLog:      maxLog,
	}
}

func (m *MetricsHub) RecordRequest(ip, path string, statusCode int, score int, lat, lng float64, user string) {
	m.totalReqs.Add(1)

	m.mu.Lock()
	defer m.mu.Unlock()

	m.reqTimestamps = append(m.reqTimestamps, time.Now())
	if len(m.reqTimestamps) > 1000 {
		m.reqTimestamps = m.reqTimestamps[len(m.reqTimestamps)-500:]
	}
}

func (m *MetricsHub) RecordAnomaly(ip string, score int, reasons []string) {
	m.anomalyReqs.Add(1)

	m.mu.Lock()
	defer m.mu.Unlock()

	e := Event{
		Type:         "anomaly",
		IP:           ip,
		AnomalyScore: score,
		Timestamp:    time.Now().UnixMilli(),
		Reasons:      reasons,
	}
	m.anomalies = append(m.anomalies, e)
	if len(m.anomalies) > 50 {
		m.anomalies = m.anomalies[len(m.anomalies)-50:]
	}
}

func (m *MetricsHub) RecordBlocked(ip string) {
	m.blockedReqs.Add(1)
}

func (m *MetricsHub) RecordEvent(e Event) {
	e.Timestamp = time.Now().UnixMilli()

	m.mu.Lock()
	defer m.mu.Unlock()

	m.log = append(m.log, e)
	if len(m.log) > m.maxLog {
		m.log = m.log[len(m.log)-m.maxLog:]
	}
}

func (m *MetricsHub) snapshot() map[string]interface{} {
	m.mu.RLock()
	defer m.mu.RUnlock()

	now := time.Now()
	secAgo := now.Add(-1 * time.Second)
	minAgo := now.Add(-1 * time.Minute)

	req1s := 0
	req1m := 0
	for _, t := range m.reqTimestamps {
		if t.After(secAgo) {
			req1s++
		}
		if t.After(minAgo) {
			req1m++
		}
	}

	alertCutoff := now.Add(-3 * time.Second)
	var topAnomalies []Event
	for _, a := range m.anomalies {
		if time.UnixMilli(a.Timestamp).After(alertCutoff) {
			topAnomalies = append(topAnomalies, a)
		}
	}
	if len(topAnomalies) > 8 {
		topAnomalies = topAnomalies[len(topAnomalies)-8:]
	}

	recentLog := m.log
	if len(recentLog) > 50 {
		recentLog = recentLog[len(recentLog)-50:]
	}

	blocked := m.blockedReqs.Load()
	anomaly := m.anomalyReqs.Load()

	return map[string]interface{}{
		"totalRequests":   m.totalReqs.Load(),
		"blockedRequests": blocked,
		"anomalyRequests": anomaly,
		"throughput1s":    req1s,
		"throughput1m":    req1m,
		"anomalies":       topAnomalies,
		"log":             recentLog,
		"timestamp":       time.Now().UnixMilli(),
	}
}

func (m *MetricsHub) broadcastData() []byte {
	data, _ := json.Marshal(m.snapshot())
	return data
}

func (m *MetricsHub) Broadcast(interval time.Duration) {
	tick := time.NewTicker(interval)
	defer tick.Stop()
	for range tick.C {
		m.mu.RLock()
		count := len(m.subscribers)
		m.mu.RUnlock()
		if count == 0 {
			continue
		}

		data := m.broadcastData()

		m.mu.RLock()
		for ch := range m.subscribers {
			select {
			case ch <- data:
			default:
			}
		}
		m.mu.RUnlock()
	}
}

func (m *MetricsHub) SSEHandler(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming unsupported", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")

	ch := make(chan []byte, 64)
	m.mu.Lock()
	m.subscribers[ch] = struct{}{}
	m.mu.Unlock()

	defer func() {
		m.mu.Lock()
		delete(m.subscribers, ch)
		m.mu.Unlock()
	}()

	notify := r.Context().Done()
	fmt.Fprintf(w, "data: %s\n\n", m.broadcastData())
	flusher.Flush()

	for {
		select {
		case data := <-ch:
			fmt.Fprintf(w, "data: %s\n\n", data)
			flusher.Flush()
		case <-notify:
			return
		}
	}
}

func (m *MetricsHub) SnapshotHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(m.snapshot())
}
