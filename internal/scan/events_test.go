package scan

import (
	"context"
	"testing"
)

func TestScanEventsNilConfigEndsWithError(t *testing.T) {
	events := (&Service{}).Scan(context.Background(), Request{})
	event, ok := <-events
	if !ok {
		t.Fatal("event channel closed without a terminal event")
	}
	if event.Kind != ErrorEvent || event.Err == nil || event.Report.Entries != nil {
		t.Fatalf("terminal event = %+v", event)
	}
	if _, ok := <-events; ok {
		t.Fatal("event channel remained open after terminal event")
	}
}
