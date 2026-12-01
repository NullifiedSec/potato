package hotcache

import "github.com/NullifiedSec/potato/internal/admission"

// Retained cache charge is added back to the measured headroom to avoid
// immediately evicting the cache merely because it occupies its own budget.
// Reserve 64 MiB of non-cache headroom and use at most one eighth of the rest.
func (c *Cache) Adapt(s admission.Sample) {
	stats := c.Stats()
	var target int64
	if s.Headroom >= 64*admission.MiB && s.CPUs > 0 {
		target = min(c.max, (s.Headroom+stats.Charged-64*admission.MiB)/8)
	}
	// Quantize to MiB to avoid tiny adjustments and needless log activity.
	target = target / admission.MiB * admission.MiB
	c.SetBudget(target)
}
