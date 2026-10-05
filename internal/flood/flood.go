package flood

import (
	"context"
	"time"
)

// Max é o maior tempo que Wait dorme.
const Max = 30 * time.Second

// Wait dorme min(requested, Max). Contexto cancelado encerra a espera e devolve ctx.Err().
// requested <= 0 devolve nil sem dormir.
func Wait(ctx context.Context, requested time.Duration) error {
	if requested <= 0 {
		return nil
	}
	d := requested
	if d > Max {
		d = Max
	}
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}
