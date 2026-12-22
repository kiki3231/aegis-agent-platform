package controlbus

import (
	"context"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
)

func TestRedisBusCancelAndConfirmBroadcast(t *testing.T) {
	mr := miniredis.RunT(t)
	cli := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	defer cli.Close()

	bus := NewRedisBus(cli)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	gotCancel := make(chan string, 1)
	gotConfirm := make(chan ConfirmMsg, 1)

	go bus.Subscribe(ctx, func(sid string) {
		gotCancel <- sid
	}, func(m ConfirmMsg) {
		gotConfirm <- m
	})
	time.Sleep(50 * time.Millisecond)

	if err := bus.PublishCancel(ctx, "sess-42"); err != nil {
		t.Fatalf("publish cancel: %v", err)
	}
	if err := bus.PublishConfirm(ctx, ConfirmMsg{
		SessionID: "sess-42", CallID: "call-1", Approved: true, Reason: "ok",
	}); err != nil {
		t.Fatalf("publish confirm: %v", err)
	}

	select {
	case sid := <-gotCancel:
		if sid != "sess-42" {
			t.Fatalf("cancel sid=%q", sid)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timeout waiting for cancel broadcast")
	}

	select {
	case cm := <-gotConfirm:
		if cm.SessionID != "sess-42" || cm.CallID != "call-1" || !cm.Approved {
			t.Fatalf("unexpected confirm msg: %+v", cm)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timeout waiting for confirm broadcast")
	}
}
