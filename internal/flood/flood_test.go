package flood_test

import (
	"context"
	"testing"
	"testing/synctest"
	"time"

	"github.com/nxxhx/telehunting-go/internal/flood"
)

func TestWait(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		requested := 45 * time.Second
		start := time.Now()
		err := flood.Wait(context.Background(), requested)
		elapsed := time.Since(start)
		if err != nil {
			t.Fatalf("err = %v", err)
		}
		if elapsed != flood.Max {
			t.Fatalf("elapsed = %s, want %s", elapsed, flood.Max)
		}
		if requested != 45*time.Second {
			t.Fatalf("requested = %s, want %s", requested, 45*time.Second)
		}
	})
}
