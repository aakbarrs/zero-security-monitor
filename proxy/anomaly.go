package proxy

import (
	"math"
	"sync"
	"time"
)

type ipRecord struct {
	timestamps []time.Time
	paths      map[string]int
	errors     int
	total      int
}

type AnomalyDetector struct {
	mu       sync.RWMutex
	ips      map[string]*ipRecord
	config   AnomalyConfig
}

type AnomalyConfig struct {
	MaxReqsPerSec   int
	MaxReqsPerMin   int
	BurstThreshold  int
	BurstWindow     time.Duration
	ErrorRateLimit  float64
	CleanupInterval time.Duration
	Retention       time.Duration
}

func NewAnomalyDetector() *AnomalyDetector {
	d := &AnomalyDetector{
		ips: make(map[string]*ipRecord),
		config: AnomalyConfig{
			MaxReqsPerSec:   50,
			MaxReqsPerMin:   500,
			BurstThreshold:  20,
			BurstWindow:     2 * time.Second,
			ErrorRateLimit:  0.2,
			CleanupInterval: 30 * time.Second,
			Retention:       5 * time.Minute,
		},
	}
	go d.cleanup()
	return d
}

func (d *AnomalyDetector) Record(ip, path string, statusCode int) {
	d.mu.Lock()
	defer d.mu.Unlock()

	now := time.Now()
	rec, ok := d.ips[ip]
	if !ok {
		rec = &ipRecord{
			paths: make(map[string]int),
		}
		d.ips[ip] = rec
	}

	rec.timestamps = append(rec.timestamps, now)
	rec.paths[path]++
	rec.total++
	if statusCode >= 400 {
		rec.errors++
	}
}

func (d *AnomalyDetector) Score(ip, path, user string) (int, []string) {
	d.mu.RLock()
	rec, ok := d.ips[ip]
	d.mu.RUnlock()

	if !ok {
		return 0, nil
	}

	d.mu.RLock()
	defer d.mu.RUnlock()

	now := time.Now()
	var reasons []string
	score := 0.0

	secAgo := now.Add(-1 * time.Second)
	minAgo := now.Add(-1 * time.Minute)
	burstAgo := now.Add(-d.config.BurstWindow)

	secCount := 0
	minCount := 0
	burstCount := 0
	for _, t := range rec.timestamps {
		if t.After(secAgo) {
			secCount++
		}
		if t.After(minAgo) {
			minCount++
		}
		if t.After(burstAgo) {
			burstCount++
		}
	}

	ratePerSec := float64(secCount)
	ratePerMin := float64(minCount)

	if ratePerSec > float64(d.config.MaxReqsPerSec) {
		s := math.Min(40, (ratePerSec/float64(d.config.MaxReqsPerSec))*40)
		score += s
		reasons = append(reasons, "high_request_rate")
	}

	if ratePerMin > float64(d.config.MaxReqsPerMin) {
		s := math.Min(20, (ratePerMin/float64(d.config.MaxReqsPerMin))*20)
		score += s
		reasons = append(reasons, "excessive_minute_rate")
	}

	if burstCount > d.config.BurstThreshold && secCount > 10 {
		s := math.Min(30, float64(burstCount-d.config.BurstThreshold)*2)
		score += s
		reasons = append(reasons, "burst_detected")
	}

	if rec.total > 0 {
		errRate := float64(rec.errors) / float64(rec.total)
		if errRate > d.config.ErrorRateLimit {
			s := math.Min(20, (errRate/d.config.ErrorRateLimit)*20)
			score += s
			reasons = append(reasons, "high_error_rate")
		}
	}

	endpointCount := len(rec.paths)
	if endpointCount > 10 {
		s := math.Min(10, float64(endpointCount-10)*1.5)
		score += s
		reasons = append(reasons, "endpoint_probing")
	}

	finalScore := int(math.Round(math.Min(100, score)))
	return finalScore, reasons
}

func (d *AnomalyDetector) cleanup() {
	tick := time.NewTicker(d.config.CleanupInterval)
	defer tick.Stop()
	for range tick.C {
		d.mu.Lock()
		cutoff := time.Now().Add(-d.config.Retention)
		for ip, rec := range d.ips {
			var valid []time.Time
			for _, t := range rec.timestamps {
				if t.After(cutoff) {
					valid = append(valid, t)
				}
			}
			if len(valid) == 0 {
				delete(d.ips, ip)
			} else {
				rec.timestamps = valid
			}
		}
		d.mu.Unlock()
	}
}
