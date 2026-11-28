package application

import (
	"context"
	"errors"
	"reflect"
	"sync"
	"testing"
)

func TestLifecycleOrder(t *testing.T) {
	var order []string
	fail := errors.New("cleanup failure")
	hooks := []Hook{
		{ID: "first", Start: func(context.Context) (Cleanup, error) {
			order = append(order, "start-first")
			return func(context.Context) error { order = append(order, "stop-first"); return nil }, nil
		}},
		{ID: "second", Start: func(context.Context) (Cleanup, error) {
			order = append(order, "start-second")
			return func(context.Context) error { order = append(order, "stop-second"); return fail }, nil
		}},
	}
	l, err := Start(context.Background(), hooks)
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Go(func() {
			if err := l.Stop(context.Background()); !errors.Is(err, fail) {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if want := []string{"start-first", "start-second", "stop-second", "stop-first"}; !reflect.DeepEqual(order, want) {
		t.Fatal(order)
	}
}
func TestRollback(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	stopped := false
	first := Hook{ID: "first", Start: func(context.Context) (Cleanup, error) {
		return func(c context.Context) error {
			if c.Err() != nil {
				t.Fatal("rollback context canceled")
			}
			stopped = true
			return nil
		}, nil
	}}
	fail := errors.New("startup failed")
	second := Hook{ID: "second", Start: func(context.Context) (Cleanup, error) { cancel(); return nil, fail }}
	if l, err := Start(ctx, []Hook{first, second}); l != nil || !errors.Is(err, fail) || !stopped {
		t.Fatal(l, err, stopped)
	}
}
func TestInvalidHooksBeforeEffects(t *testing.T) {
	calls := 0
	h := Hook{ID: "test", Start: func(context.Context) (Cleanup, error) { calls++; return nil, nil }}
	if _, err := Start(context.Background(), []Hook{h, h}); err == nil || calls != 0 {
		t.Fatal(err, calls)
	}
}
