//go:build !linux

package observability

import "time"

func processRSS() (uint64, bool)        { return 0, false }
func processCPU() (time.Duration, bool) { return 0, false }
