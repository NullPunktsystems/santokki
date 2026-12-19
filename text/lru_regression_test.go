// SPDX-License-Identifier: Unlicense OR MIT

package text

import "testing"

func TestLRUDuplicateKeyNoOrphanLeak(t *testing.T) {
	var c lru[int, string]
	// Repeatedly overwrite the same key more than maxSize times.
	for i := range maxSize + 200 {
		c.Put(42, "v")
		_ = i
	}
	if len(c.m) != 1 {
		t.Fatalf("len(m) = %d, want 1", len(c.m))
	}
	// Count nodes in the doubly-linked list between tail and head.
	nodes := 0
	for n := c.tail.next; n != c.head; n = n.next {
		nodes++
		if nodes > 5 {
			t.Fatalf("orphaned nodes leaked in LRU linked list (count > 5)")
		}
	}
	if nodes != 1 {
		t.Fatalf("linked list node count = %d, want 1", nodes)
	}
}
