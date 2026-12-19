// SPDX-License-Identifier: Apache-2.0

// Package undo provides a zero-allocation, bounded Undo/Redo command history
// with atomic transactions, time-windowed coalescing for continuous slider/drag
// edits, and savepoint dirty-state tracking.
package undo

import "time"

// DefaultCapacity is the default bounded ring-buffer capacity when NewStack is
// called with capacity <= 0.
const DefaultCapacity = 256

// DefaultCoalesceWindow is the default time window within which consecutive
// commands carrying the same non-zero CoalesceKey are merged into one entry.
const DefaultCoalesceWindow = 300 * time.Millisecond

// Command is implemented by reversible edit actions stored in a Stack.
type Command interface {
	Apply()
	Revert()
}

// Coalescer attempts to merge next into prev in place (e.g. updating a slider's
// final value while preserving its original pre-drag value). Returning true
// consumes next into prev without creating a new undo entry.
type Coalescer[C Command] func(prev *C, next C) bool

type entry[C Command] struct {
	cmd         C
	txID        uint64
	coalesceKey uint64
	timestamp   time.Time
	revision    uint64
}

// Stack is a zero-allocation, bounded ring-buffer Undo/Redo history for
// commands of type C. Once constructed via NewStack, Push, Undo, Redo,
// BeginTransaction, CommitTransaction, RollbackTransaction, and Coalesce
// perform 0 heap allocations.
type Stack[C Command] struct {
	entries        []entry[C]
	cap            int
	head           int // ring index of oldest retained entry
	count          int // total valid entries (undoable + redoable)
	cursor         int // number of undoable entries (0 <= cursor <= count)
	baseRevision   uint64
	nextRevision   uint64
	savedRevision  uint64
	activeTxID     uint64
	nextTxID       uint64
	txDepth        int
	coalesceWindow time.Duration
	coalescer      Coalescer[C]
}

// NewStack allocates a bounded undo Stack with the given entry capacity.
// Non-positive capacity defaults to DefaultCapacity.
func NewStack[C Command](capacity int) *Stack[C] {
	if capacity <= 0 {
		capacity = DefaultCapacity
	}
	return &Stack[C]{
		entries:        make([]entry[C], capacity),
		cap:            capacity,
		coalesceWindow: DefaultCoalesceWindow,
	}
}

// SetCoalesceWindow configures the time window for coalescing consecutive edits
// with matching non-zero keys. Non-positive durations disable time-windowed
// coalescing.
func (s *Stack[C]) SetCoalesceWindow(d time.Duration) {
	s.coalesceWindow = d
}

// SetCoalescer installs the merge callback used by PushCoalesced.
func (s *Stack[C]) SetCoalescer(fn Coalescer[C]) {
	s.coalescer = fn
}

// Capacity returns the maximum number of command entries retained by the ring buffer.
//
//syubil:ensures result >= 0
func (s *Stack[C]) Capacity() int {
	if s.cap < 0 {
		return 0
	}
	return s.cap
}

// Len returns the number of currently undoable entries.
//
//syubil:ensures result >= 0
func (s *Stack[C]) Len() int {
	if s.cursor < 0 {
		return 0
	}
	return s.cursor
}

// RedoLen returns the number of currently redoable entries.
//
//syubil:ensures result >= 0
func (s *Stack[C]) RedoLen() int {
	d := s.count - s.cursor
	if d < 0 {
		return 0
	}
	return d
}

// CanUndo reports whether at least one command can be undone.
func (s *Stack[C]) CanUndo() bool {
	return s.cursor > 0
}

// CanRedo reports whether at least one command can be redone.
func (s *Stack[C]) CanRedo() bool {
	return s.cursor < s.count
}

// InTransaction reports whether a Transaction is currently open.
func (s *Stack[C]) InTransaction() bool {
	return s.txDepth > 0
}

// Revision returns the monotonic revision identifier of the current document state.
func (s *Stack[C]) Revision() uint64 {
	if s.cursor == 0 || s.cap <= 0 {
		return s.baseRevision
	}
	idx := ringIndex(s.head, s.cursor-1, s.cap)
	return s.entries[idx].revision
}

// MarkSaved records the current revision as the clean savepoint so IsDirty
// returns false until the state diverges from this revision.
func (s *Stack[C]) MarkSaved() {
	s.savedRevision = s.Revision()
}

// IsDirty reports whether the current revision differs from the last MarkSaved
// savepoint (or the initial clean state 0 if MarkSaved has not been called).
func (s *Stack[C]) IsDirty() bool {
	return s.Revision() != s.savedRevision
}

// Clear resets the entire history without releasing the backing ring buffer.
func (s *Stack[C]) Clear() {
	var zero entry[C]
	for i := 0; i < s.count && i < len(s.entries); i++ {
		idx := ringIndex(s.head, i, s.cap)
		s.entries[idx] = zero
	}
	s.head = 0
	s.count = 0
	s.cursor = 0
	s.txDepth = 0
	s.activeTxID = 0
	s.nextRevision++
	s.baseRevision = s.nextRevision
}

// Push records cmd on the stack (without calling cmd.Apply) and discards any
// redoable future entries. Zero heap allocations.
func (s *Stack[C]) Push(cmd C) {
	s.PushCoalesced(cmd, 0, time.Time{})
}

// PushCoalesced records cmd and, when key != 0 and within the coalesce window
// of the previous entry with the same key (outside of mismatched transactions),
// merges it into the previous entry using the configured Coalescer.
// Zero heap allocations.
func (s *Stack[C]) PushCoalesced(cmd C, key uint64, now time.Time) {
	if s.cap <= 0 || len(s.entries) < s.cap {
		return
	}

	// Discard any redoable entries ahead of cursor.
	if s.cursor < s.count {
		var zero entry[C]
		for i := s.cursor; i < s.count; i++ {
			idx := ringIndex(s.head, i, s.cap)
			s.entries[idx] = zero
		}
		s.count = s.cursor
	}

	// Attempt time-windowed coalescing into the top entry.
	if key != 0 && s.cursor > 0 && s.coalescer != nil && s.coalesceWindow > 0 {
		topIdx := ringIndex(s.head, s.cursor-1, s.cap)
		top := &s.entries[topIdx]
		withinWindow := !now.IsZero() && !top.timestamp.IsZero() && now.Sub(top.timestamp) <= s.coalesceWindow && now.Sub(top.timestamp) >= 0
		if top.coalesceKey == key && top.txID == s.activeTxID && withinWindow {
			if s.coalescer(&top.cmd, cmd) {
				s.nextRevision++
				top.timestamp = now
				top.revision = s.nextRevision
				return
			}
		}
	}

	// Evict oldest entry when ring buffer is full.
	if s.count == s.cap {
		s.evictOldest()
	}

	s.nextRevision++
	idx := ringIndex(s.head, s.cursor, s.cap)
	s.entries[idx] = entry[C]{
		cmd:         cmd,
		txID:        s.activeTxID,
		coalesceKey: key,
		timestamp:   now,
		revision:    s.nextRevision,
	}
	s.cursor++
	s.count = s.cursor
}

// Undo reverts the most recent command (or entire atomic transaction) and
// returns true if at least one command was reverted. Zero heap allocations.
func (s *Stack[C]) Undo() bool {
	if s.cursor <= 0 || s.cap <= 0 || len(s.entries) < s.cap {
		return false
	}
	topIdx := ringIndex(s.head, s.cursor-1, s.cap)
	txID := s.entries[topIdx].txID

	for s.cursor > 0 {
		idx := ringIndex(s.head, s.cursor-1, s.cap)
		if txID != 0 && s.entries[idx].txID != txID {
			break
		}
		s.entries[idx].cmd.Revert()
		s.cursor--
		if txID == 0 {
			break
		}
	}
	return true
}

// Redo re-applies the next undone command (or entire atomic transaction) and
// returns true if at least one command was re-applied. Zero heap allocations.
func (s *Stack[C]) Redo() bool {
	if s.cursor >= s.count || s.cap <= 0 || len(s.entries) < s.cap {
		return false
	}
	nextIdx := ringIndex(s.head, s.cursor, s.cap)
	txID := s.entries[nextIdx].txID

	for s.cursor < s.count {
		idx := ringIndex(s.head, s.cursor, s.cap)
		if txID != 0 && s.entries[idx].txID != txID {
			break
		}
		s.entries[idx].cmd.Apply()
		s.cursor++
		if txID == 0 {
			break
		}
	}
	return true
}

// Transaction is a zero-allocation value-type handle for grouping multiple
// Push operations into one atomic Undo/Redo step.
type Transaction[C Command] struct {
	stack  *Stack[C]
	closed bool
}

// BeginTransaction starts a new atomic transaction (nested calls join the
// outermost open transaction).
func (s *Stack[C]) BeginTransaction() Transaction[C] {
	if s.txDepth == 0 {
		s.nextTxID++
		s.activeTxID = s.nextTxID
	}
	s.txDepth++
	return Transaction[C]{stack: s}
}

// Commit finishes this Transaction handle. The transaction becomes sealed when
// the outermost handle commits.
func (tx *Transaction[C]) Commit() {
	if tx.closed || tx.stack == nil {
		return
	}
	tx.closed = true
	if tx.stack.txDepth > 0 {
		tx.stack.txDepth--
		if tx.stack.txDepth == 0 {
			tx.stack.activeTxID = 0
		}
	}
}

// Rollback reverts and discards all commands pushed during the active
// transaction.
func (tx *Transaction[C]) Rollback() {
	if tx.closed || tx.stack == nil {
		return
	}
	tx.closed = true
	s := tx.stack
	if s.txDepth <= 0 {
		return
	}
	s.txDepth--
	if s.txDepth > 0 {
		return
	}
	txID := s.activeTxID
	s.activeTxID = 0
	if txID == 0 || s.cap <= 0 || len(s.entries) < s.cap {
		return
	}
	var zero entry[C]
	for s.cursor > 0 {
		idx := ringIndex(s.head, s.cursor-1, s.cap)
		if s.entries[idx].txID != txID {
			break
		}
		s.entries[idx].cmd.Revert()
		s.entries[idx] = zero
		s.cursor--
		s.count = s.cursor
	}
}

func (s *Stack[C]) evictOldest() {
	if s.count <= 0 || s.cap <= 0 || len(s.entries) < s.cap {
		return
	}
	var zero entry[C]
	evictedTx := s.entries[s.head].txID
	for s.count > 0 {
		if evictedTx != 0 && s.entries[s.head].txID != evictedTx {
			break
		}
		s.baseRevision = s.entries[s.head].revision
		s.entries[s.head] = zero
		s.head = ringIndex(s.head, 1, s.cap)
		s.count--
		if s.cursor > 0 {
			s.cursor--
		}
		if evictedTx == 0 {
			break
		}
	}
}

// ringIndex computes (head + offset) % capacity safely.
//
//syubil:requires capacity > 0 && head >= 0 && head < capacity && offset >= 0 && offset <= capacity
//syubil:ensures result >= 0 && result < capacity
func ringIndex(head, offset, capacity int) int {
	if capacity <= 0 {
		return 0
	}
	idx := head + offset
	if idx >= capacity {
		idx -= capacity
	}
	if idx < 0 || idx >= capacity {
		return 0
	}
	return idx
}
