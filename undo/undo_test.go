// SPDX-License-Identifier: Apache-2.0

package undo

import (
	"testing"
	"time"
)

type setValueCmd struct {
	target *int
	oldVal int
	newVal int
}

func (c setValueCmd) Apply()  { *c.target = c.newVal }
func (c setValueCmd) Revert() { *c.target = c.oldVal }

func TestPushUndoRedoAndSavepoint(t *testing.T) {
	val := 0
	s := NewStack[setValueCmd](16)

	if s.IsDirty() || s.CanUndo() || s.CanRedo() {
		t.Fatalf("fresh stack should be clean and empty")
	}

	// Push 0 -> 10 -> 20.
	c1 := setValueCmd{target: &val, oldVal: 0, newVal: 10}
	c1.Apply()
	s.Push(c1)

	c2 := setValueCmd{target: &val, oldVal: 10, newVal: 20}
	c2.Apply()
	s.Push(c2)

	if !s.IsDirty() || val != 20 || s.Len() != 2 || s.RedoLen() != 0 {
		t.Fatalf("after 2 pushes: dirty=%v val=%d len=%d redo=%d", s.IsDirty(), val, s.Len(), s.RedoLen())
	}

	// Save at val == 20.
	s.MarkSaved()
	if s.IsDirty() {
		t.Fatalf("stack should be clean immediately after MarkSaved")
	}

	// Undo to 10 -> dirty; Redo back to 20 -> clean!
	if !s.Undo() || val != 10 || !s.IsDirty() {
		t.Fatalf("after undo: val=%d dirty=%v", val, s.IsDirty())
	}
	if !s.Redo() || val != 20 || s.IsDirty() {
		t.Fatalf("after redo to savepoint: val=%d dirty=%v", val, s.IsDirty())
	}

	// Undo to 10, then branch with 10 -> 30: redo stack discarded, stays dirty.
	s.Undo()
	c3 := setValueCmd{target: &val, oldVal: 10, newVal: 30}
	c3.Apply()
	s.Push(c3)
	if s.CanRedo() || !s.IsDirty() || val != 30 {
		t.Fatalf("after branch: canRedo=%v dirty=%v val=%d", s.CanRedo(), s.IsDirty(), val)
	}
}

func TestTimeWindowedCoalesce(t *testing.T) {
	val := 0
	s := NewStack[setValueCmd](16)
	s.SetCoalesceWindow(300 * time.Millisecond)
	s.SetCoalescer(func(prev *setValueCmd, next setValueCmd) bool {
		if prev.target != next.target {
			return false
		}
		prev.newVal = next.newVal
		return true
	})

	t0 := time.Unix(1000, 0)
	const sliderKey uint64 = 42

	// Drag slider continuously: 0 -> 5 -> 12 -> 25 within 200ms -> 1 entry!
	for i, nextVal := range []int{5, 12, 25} {
		cmd := setValueCmd{target: &val, oldVal: val, newVal: nextVal}
		cmd.Apply()
		s.PushCoalesced(cmd, sliderKey, t0.Add(time.Duration(i*100)*time.Millisecond))
	}
	if s.Len() != 1 || val != 25 {
		t.Fatalf("expected 1 coalesced entry, got len=%d val=%d", s.Len(), val)
	}

	// Next edit after 500ms exceeds window -> new entry!
	cmd := setValueCmd{target: &val, oldVal: val, newVal: 40}
	cmd.Apply()
	s.PushCoalesced(cmd, sliderKey, t0.Add(700*time.Millisecond))
	if s.Len() != 2 || val != 40 {
		t.Fatalf("expected 2 entries after window expiry, got len=%d val=%d", s.Len(), val)
	}

	// Undo once -> 25, undo twice -> 0 (original pre-drag value preserved!).
	s.Undo()
	if val != 25 {
		t.Fatalf("after first undo val=%d, want 25", val)
	}
	s.Undo()
	if val != 0 {
		t.Fatalf("after second undo val=%d, want 0", val)
	}
}

func TestTransactionCommitAndRollback(t *testing.T) {
	a, b := 0, 0
	s := NewStack[setValueCmd](16)

	tx := s.BeginTransaction()
	c1 := setValueCmd{target: &a, oldVal: 0, newVal: 1}
	c1.Apply()
	s.Push(c1)

	// Nested transaction joins outer transaction.
	inner := s.BeginTransaction()
	c2 := setValueCmd{target: &b, oldVal: 0, newVal: 2}
	c2.Apply()
	s.Push(c2)
	inner.Commit()
	tx.Commit()

	if s.InTransaction() || a != 1 || b != 2 {
		t.Fatalf("after commit: inTx=%v a=%d b=%d", s.InTransaction(), a, b)
	}

	// Single Undo reverts BOTH a and b atomically!
	if !s.Undo() || a != 0 || b != 0 || s.CanUndo() {
		t.Fatalf("atomic undo failed: a=%d b=%d canUndo=%v", a, b, s.CanUndo())
	}
	// Single Redo re-applies BOTH a and b atomically!
	if !s.Redo() || a != 1 || b != 2 || s.CanRedo() {
		t.Fatalf("atomic redo failed: a=%d b=%d canRedo=%v", a, b, s.CanRedo())
	}

	// Rollback reverts and discards uncommitted transaction edits.
	rb := s.BeginTransaction()
	c3 := setValueCmd{target: &a, oldVal: 1, newVal: 99}
	c3.Apply()
	s.Push(c3)
	rb.Rollback()
	if a != 1 || s.Len() != 2 {
		t.Fatalf("rollback failed: a=%d len=%d", a, s.Len())
	}
}

func TestBoundedEviction(t *testing.T) {
	val := 0
	s := NewStack[setValueCmd](4)
	for i := 1; i <= 10; i++ {
		cmd := setValueCmd{target: &val, oldVal: i - 1, newVal: i}
		cmd.Apply()
		s.Push(cmd)
	}
	if s.Len() != 4 || val != 10 {
		t.Fatalf("bounded stack len=%d val=%d, want len=4 val=10", s.Len(), val)
	}

	steps := 0
	for s.Undo() {
		steps++
	}
	if steps != 4 || val != 6 {
		t.Fatalf("evicted stack undid %d steps to val=%d, want 4 steps to val=6", steps, val)
	}
}

func TestZeroAllocations(t *testing.T) {
	val := 0
	s := NewStack[setValueCmd](32)
	s.SetCoalescer(func(prev *setValueCmd, next setValueCmd) bool {
		prev.newVal = next.newVal
		return true
	})

	if allocs := testing.AllocsPerRun(100, func() {
		cmd := setValueCmd{target: &val, oldVal: val, newVal: val + 1}
		cmd.Apply()
		s.Push(cmd)
		s.Undo()
		s.Redo()
	}); allocs != 0 {
		t.Errorf("Push/Undo/Redo allocated %.0f times, want 0", allocs)
	}

	t0 := time.Unix(2000, 0)
	if allocs := testing.AllocsPerRun(100, func() {
		cmd := setValueCmd{target: &val, oldVal: val, newVal: val + 1}
		cmd.Apply()
		s.PushCoalesced(cmd, 7, t0)
	}); allocs != 0 {
		t.Errorf("PushCoalesced allocated %.0f times, want 0", allocs)
	}

	if allocs := testing.AllocsPerRun(100, func() {
		tx := s.BeginTransaction()
		cmd := setValueCmd{target: &val, oldVal: val, newVal: val + 1}
		cmd.Apply()
		s.Push(cmd)
		tx.Commit()
		s.Undo()
	}); allocs != 0 {
		t.Errorf("Transaction allocated %.0f times, want 0", allocs)
	}
}

func BenchmarkUndoPushUndoRedo(b *testing.B) {
	val := 0
	s := NewStack[setValueCmd](64)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		cmd := setValueCmd{target: &val, oldVal: val, newVal: i}
		cmd.Apply()
		s.Push(cmd)
		s.Undo()
		s.Redo()
	}
}

func BenchmarkUndoCoalesce(b *testing.B) {
	val := 0
	s := NewStack[setValueCmd](64)
	s.SetCoalescer(func(prev *setValueCmd, next setValueCmd) bool {
		prev.newVal = next.newVal
		return true
	})
	now := time.Unix(3000, 0)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		cmd := setValueCmd{target: &val, oldVal: val, newVal: i}
		cmd.Apply()
		s.PushCoalesced(cmd, 1, now)
	}
}
