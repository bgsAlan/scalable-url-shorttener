package analytics

import (
	"context"
	"encoding/json"
	"testing"
	"time"
)

type fakeBroadcaster struct {
	hub *Hub
}

func (f fakeBroadcaster) Publish(_ context.Context, payload []byte) {
	var ev ClickEvent
	if err := json.Unmarshal(payload, &ev); err == nil {
		f.hub.PublishLocal(ev)
	}
}

func TestHubBroadcastAcrossInstances(t *testing.T) {
	hubA := NewHub()
	hubB := NewHub()
	// Simulate Redis Pub/Sub relaying hubA publishes into hubB.
	hubA.SetBroadcaster(fakeBroadcaster{hub: hubB})

	chB, cancel := hubB.Subscribe("owner-1", false, "url-1")
	defer cancel()

	owner := "owner-1"
	hubA.Publish(ClickEvent{
		ID:         "ev-1",
		ShortURLID: "url-1",
		OwnerID:    &owner,
		Code:       "demo",
		ClickedAt:  time.Now().UTC(),
	})

	select {
	case got := <-chB:
		if got.ID != "ev-1" || got.Code != "demo" {
			t.Fatalf("unexpected relayed event: %+v", got)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for cross-instance SSE event")
	}
}
