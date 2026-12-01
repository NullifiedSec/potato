package main

import (
	"fmt"
	"runtime"
	"runtime/debug"
	"sync"

	"github.com/NullifiedSec/potato/internal/content"
)

const maxPackWorkers = 8
const mib = int64(1 << 20)

// Advisory, deliberately conservative: compression and external math tools
// have memory costs outside Go's live heap. Unknown resource data means one.
func autoWorkerBudget(cpu int, headroom, soft int64) int {
	if headroom < 0 {
		return 1
	}
	n := min(maxPackWorkers, max(1, cpu))
	n = min(n, int(max(1, (headroom-256*mib)/(256*mib))))
	if soft > 0 && soft < 1<<60 {
		n = min(n, int(max(1, (soft-64*mib)/(128*mib))))
	}
	return max(1, n)
}
func packWorkers(requested int) int {
	if requested != 0 {
		return requested
	}
	return autoWorkerBudget(runtime.GOMAXPROCS(0), memoryHeadroom(), debug.SetMemoryLimit(-1))
}

type packResult struct {
	bundle *content.Bundle
	reused bool
	err    error
}
type packJob struct{ id, locale, path, fingerprint, math string }

// No unbounded queue: a batch owns at most one article result per worker.
// Wait for every started job before releasing the checkpoint directory lock.
// Only the caller appends to the spool in canonical source order.
func compileBatch(root string, jobs []packJob) []packResult {
	results := make([]packResult, len(jobs))
	var wg sync.WaitGroup
	for i, j := range jobs {
		wg.Go(func() {
			b, reused, err := loadOrCompileCheckpoint(root, j.id, j.locale, j.path, j.fingerprint, j.math)
			if err != nil {
				err = fmt.Errorf("%s: %w", j.id, err)
			}
			results[i] = packResult{b, reused, err}
		})
	}
	wg.Wait()
	return results
}
