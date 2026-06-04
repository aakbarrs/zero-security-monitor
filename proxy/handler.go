package proxy

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strings"
)

type contextKey string

const (
	ctxIP    contextKey = "ip"
	ctxScore contextKey = "score"
	ctxUser  contextKey = "user"
)

type ReverseHandler struct {
	target   *url.URL
	proxy    *httputil.ReverseProxy
	auth     *Auth
	detector *AnomalyDetector
	metrics  *MetricsHub
	blocker  *Blocker
}

func NewReverseHandler(targetURL string, auth *Auth, detector *AnomalyDetector, metrics *MetricsHub, blocker *Blocker) *ReverseHandler {
	target, err := url.Parse(targetURL)
	if err != nil {
		panic(fmt.Sprintf("invalid target URL: %v", err))
	}

	h := &ReverseHandler{
		target:   target,
		auth:     auth,
		detector: detector,
		metrics:  metrics,
		blocker:  blocker,
	}

	h.proxy = &httputil.ReverseProxy{
		Director: func(req *http.Request) {
			req.URL.Scheme = target.Scheme
			req.URL.Host = target.Host
			req.Host = target.Host

			if ip, ok := req.Context().Value(ctxIP).(string); ok {
				req.Header.Set("X-Forwarded-For", ip)
			}
			if score, ok := req.Context().Value(ctxScore).(int); ok {
				req.Header.Set("X-Anomaly-Score", fmt.Sprintf("%d", score))
			}
			if user, ok := req.Context().Value(ctxUser).(string); ok {
				req.Header.Set("X-User", user)
			}
		},
		ModifyResponse: func(resp *http.Response) error {
			req := resp.Request
			ip, _ := req.Context().Value(ctxIP).(string)
			score, _ := req.Context().Value(ctxScore).(int)
			user, _ := req.Context().Value(ctxUser).(string)
			h.metrics.RecordRequest(ip, req.URL.Path, resp.StatusCode, score, 0, 0, user)
			return nil
		},
	}

	return h
}

func (h *ReverseHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/api/login" || r.URL.Path == "/api/metrics" {
		http.Error(w, `{"error":"not found"}`, http.StatusNotFound)
		return
	}

	ip := clientIP(r)

	if h.blocker.IsBlocked(ip) {
		h.metrics.RecordEvent(Event{Type: "blocked_request", IP: ip, Path: r.URL.Path})
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusForbidden)
		w.Write([]byte(`{"error":"access denied: IP blocked"}`))
		return
	}

	if h.blocker.IsRouteDisabled(r.URL.Path) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusServiceUnavailable)
		w.Write([]byte(`{"error":"route disabled"}`))
		return
	}

	claims, err := h.auth.AuthenticateRequest(r)
	if err != nil {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusUnauthorized)
		w.Write([]byte(`{"error":"unauthorized: ` + err.Error() + `"}`))
		return
	}

	score, reasons := h.detector.Score(ip, r.URL.Path, claims.Subject)
	if score > 80 {
		h.metrics.RecordAnomaly(ip, score, reasons)
		h.metrics.RecordEvent(Event{Type: "anomaly_blocked", IP: ip, Path: r.URL.Path, AnomalyScore: score, Reasons: reasons})
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusTooManyRequests)
		w.Write([]byte(`{"error":"request blocked: anomalous pattern detected"}`))
		return
	}

	if score > 30 {
		h.metrics.RecordAnomaly(ip, score, reasons)
	}

	ctx := context.WithValue(r.Context(), ctxIP, ip)
	ctx = context.WithValue(ctx, ctxScore, score)
	ctx = context.WithValue(ctx, ctxUser, claims.Subject)

	h.detector.Record(ip, r.URL.Path, 200)

	h.proxy.ServeHTTP(w, r.WithContext(ctx))
}

func clientIP(r *http.Request) string {
	if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
		parts := strings.Split(xff, ",")
		return strings.TrimSpace(parts[0])
	}
	if xri := r.Header.Get("X-Real-IP"); xri != "" {
		return xri
	}
	addr := r.RemoteAddr
	if idx := strings.LastIndex(addr, ":"); idx != -1 {
		return addr[:idx]
	}
	return addr
}


