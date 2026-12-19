// SPDX-License-Identifier: Unlicense OR MIT

package layout_test

import (
	"testing"

	"github.com/NullPunktsystems/santokki/layout"
)

func TestSpacingStringSpaceBetween(t *testing.T) {
	if got := layout.SpaceBetween.String(); got != "SpaceBetween" {
		t.Fatalf("SpaceBetween.String() = %q, want %q", got, "SpaceBetween")
	}
}
