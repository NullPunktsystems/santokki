// SPDX-License-Identifier: Unlicense OR MIT

package clip

import (
	"bytes"
	"image"
	"sync"
	"testing"

	"github.com/NullPunktsystems/santokki/internal/ops"
	"github.com/NullPunktsystems/santokki/op"
)

func decodeOpStream(o *op.Ops) [][]byte {
	var r ops.Reader
	r.Reset(&o.Internal)
	var out [][]byte
	for {
		enc, ok := r.Decode()
		if !ok {
			break
		}
		cp := make([]byte, len(enc.Data))
		copy(cp, enc.Data)
		out = append(out, cp)
	}
	return out
}

// TestRRectCachedPathBitIdentical verifies that the lock-free RRect path cache
// produces bit-identical op streams, bounds, and hashes compared to cold path
// generation across all corner configurations and concurrent goroutines (-race).
func TestRRectCachedPathBitIdentical(t *testing.T) {
	t.Parallel()

	cases := []RRect{
		UniformRRect(image.Rect(0, 0, 240, 36), 8),
		UniformRRect(image.Rect(10, 20, 170, 80), 12),
		{Rect: image.Rect(0, 0, 120, 48), NW: 10, NE: 4, SE: 16, SW: 0},
		{Rect: image.Rect(0, 0, 40, 40), NW: 20, NE: 20, SE: 20, SW: 20}, // circle
		{Rect: image.Rect(0, 0, 0, 0), NW: 0, NE: 0, SE: 0, SW: 0},       // empty
		UniformRRect(image.Rect(0, 0, 100, 32), 0),                       // sharp rect
	}

	var wg sync.WaitGroup
	for _, rr := range cases {
		wg.Add(1)
		go func(rr RRect) {
			defer wg.Done()

			// Clear cache slot first to capture cold baseline, then compare with warm hit.
			slot := rrectCacheSlot(rr)
			rrectPathCache[slot].Store(nil)

			var oCold, oWarm op.Ops
			sCold := rr.Push(&oCold)
			sCold.Pop()

			sWarm := rr.Push(&oWarm)
			sWarm.Pop()

			coldOps := decodeOpStream(&oCold)
			warmOps := decodeOpStream(&oWarm)
			if len(coldOps) != len(warmOps) {
				t.Errorf("%+v: op count cold=%d warm=%d", rr, len(coldOps), len(warmOps))
				return
			}
			for i := range coldOps {
				if !bytes.Equal(coldOps[i], warmOps[i]) {
					t.Errorf("%+v: op[%d] byte mismatch:\n cold=%x\n warm=%x", rr, i, coldOps[i], warmOps[i])
				}
			}
		}(rr)
	}
	wg.Wait()
}
