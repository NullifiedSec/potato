package admission

import (
	"context"
	"log/slog"
	"math"
	"runtime"
	"time"
)

const MaxRequests = 64
const MaxConnections = 128
const MiB int64 = 1 << 20

type Limits struct{ Requests, Connections int }
type Sample struct {
	Headroom int64
	CPUs     float64
}

func Target(s Sample) Limits {
	if s.Headroom < 16*MiB || s.CPUs <= 0 || math.IsNaN(s.CPUs) {
		return Limits{1, 8}
	}
	n := 4
	switch {
	case s.Headroom >= 256*MiB:
		n = 64
	case s.Headroom >= 128*MiB:
		n = 32
	case s.Headroom >= 64*MiB:
		n = 16
	case s.Headroom >= 32*MiB:
		n = 8
	}
	cpu := max(8, int(math.Ceil(16*min(s.CPUs, 4))))
	n = min(n, cpu)
	return Limits{n, max(8, 2*n)}
}

// Controller updates only at startup and on the single sampling goroutine.
// Requests never perform resource discovery. Probe lane is fixed and separate.
type Controller struct {
	Requests, Connections, Probes *Gate
	adaptive, separate            bool
	current, candidate            Limits
	healthy                       int
}

func New(survival, adaptive bool) *Controller {
	l := Limits{MaxRequests, MaxConnections}
	if survival || adaptive {
		l = Limits{1, 8}
	}
	return &Controller{Requests: NewGate(l.Requests), Connections: NewGate(l.Connections), Probes: NewGate(2), adaptive: adaptive, separate: survival || adaptive, current: l}
}
func (c *Controller) SeparateProbes() bool { return c.separate }
func (c *Controller) apply(l Limits, logger *slog.Logger) {
	if l == c.current {
		return
	}
	old := c.current
	c.Requests.SetLimit(l.Requests)
	c.Connections.SetLimit(l.Connections)
	c.current = l
	logger.Info("admission changed", "requests", l.Requests, "connections", l.Connections, "previous_requests", old.Requests)
}
func (c *Controller) Initialize(logger *slog.Logger, observers ...func(Sample)) {
	if c.adaptive {
		s := ResourceSample()
		c.apply(Target(s), logger)
		for _, observe := range observers {
			observe(s)
		}
		logger.Info("adaptive admission ready", "requests", c.current.Requests, "connections", c.current.Connections)
	}
}
func (c *Controller) update(s Sample, logger *slog.Logger) {
	target := Target(s)
	if target.Requests <= c.current.Requests {
		c.healthy = 0
		c.apply(target, logger)
		return
	}
	if c.candidate != target {
		c.candidate = target
		c.healthy = 0
	}
	c.healthy++
	// Immediate downshift; three consecutive matching healthy samples to recover.
	if c.healthy >= 3 {
		c.apply(target, logger)
		c.healthy = 0
	}
}
func (c *Controller) Run(ctx context.Context, logger *slog.Logger, observers ...func(Sample)) {
	if !c.adaptive {
		return
	}
	t := time.NewTicker(time.Second)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			s := ResourceSample()
			c.update(s, logger)
			for _, observe := range observers {
				observe(s)
			}
		}
	}
}

// ResourceSample reads advisory resource headroom outside request paths.
func ResourceSample() Sample {
	s := systemSample()
	s.CPUs = min(s.CPUs, float64(runtime.GOMAXPROCS(0)))
	return s
}
