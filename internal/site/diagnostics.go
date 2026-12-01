package site

import "github.com/NullifiedSec/potato/internal/hotcache"

type GateStats struct {
	Limit int `json:"limit"`
	Used  int `json:"used"`
}
type DiagnosticStats struct {
	Ready       bool            `json:"ready"`
	Generation  uint64          `json:"generation"`
	Requests    GateStats       `json:"requests"`
	Connections GateStats       `json:"connections"`
	Probes      GateStats       `json:"probes"`
	PackedCache *hotcache.Stats `json:"packedCache,omitempty"`
}

// DiagnosticStats is operator-only. Counters are cumulative for the current
// generation; gate samples are individually consistent, not a global transaction.
func (s *Service) DiagnosticStats() DiagnosticStats {
	out := DiagnosticStats{Ready: s.ready.Load()}
	out.Requests.Limit, out.Requests.Used = s.Admission.Requests.Snapshot()
	out.Connections.Limit, out.Connections.Used = s.Admission.Connections.Snapshot()
	out.Probes.Limit, out.Probes.Used = s.Admission.Probes.Snapshot()
	v := s.versions
	v.mu.Lock()
	defer v.mu.Unlock()
	if !v.closed {
		out.Generation = v.current.serial
		if v.current.cache != nil {
			stats := v.current.cache.Stats()
			out.PackedCache = &stats
		}
	}
	return out
}
