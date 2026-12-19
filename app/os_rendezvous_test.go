// SPDX-License-Identifier: Unlicense OR MIT

package app

import (
	"testing"
	"time"
)

func TestWindowRendezvousLifecycle(t *testing.T) {
	wr := newWindowRendezvous()
	defer wr.close()

	want := windowAndConfig{options: []Option{Title("test")}}
	select {
	case wr.in <- want:
	case <-time.After(time.Second):
		t.Fatal("timed out sending to windowRendezvous")
	}

	select {
	case got := <-wr.out:
		if len(got.options) != 1 {
			t.Fatalf("got %d options, want 1", len(got.options))
		}
	case <-time.After(time.Second):
		t.Fatal("timed out receiving from windowRendezvous")
	}

	// Idempotent close must cleanly exit the goroutine without panicking.
	wr.close()
	wr.close()
}
