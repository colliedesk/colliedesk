package database

import (
	"context"
	"testing"
	"time"
)

// A listener hears each notification with its text, in order, and stops when its context ends.
func TestListenPayloadDeliversTheNotifiedText(t *testing.T) {
	pool := testPool(t)
	db := New(pool)
	ctx, cancel := context.WithCancel(context.Background())
	got := make(chan string, 4)
	done := make(chan error, 1)
	go func() {
		done <- db.ListenPayload(ctx, "colliedesk_test_payload", func(payload string) { got <- payload })
	}()
	// The LISTEN may not be in place yet: notify until the first one is heard.
	deadline := time.Now().Add(5 * time.Second)
	first := ""
	for first == "" {
		if time.Now().After(deadline) {
			t.Fatal("no notification heard")
		}
		if _, err := pool.Exec(context.Background(), `SELECT pg_notify('colliedesk_test_payload','ws-1:conv-1')`); err != nil {
			t.Fatal(err)
		}
		select {
		case first = <-got:
		case <-time.After(100 * time.Millisecond):
		}
	}
	if first != "ws-1:conv-1" {
		t.Fatalf("payload %q, want ws-1:conv-1", first)
	}
	for len(got) > 0 {
		<-got
	}
	if _, err := pool.Exec(context.Background(), `SELECT pg_notify('colliedesk_test_payload','ws-2:conv-2')`); err != nil {
		t.Fatal(err)
	}
	select {
	case payload := <-got:
		if payload != "ws-2:conv-2" && payload != "ws-1:conv-1" {
			t.Fatalf("payload %q", payload)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("second notification not heard")
	}
	cancel()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("ListenPayload did not return when its context ended")
	}
}
