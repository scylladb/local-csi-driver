// Copyright (c) 2023 ScyllaDB.

package xfs

import "testing"

func TestBytesToBlocks(t *testing.T) {
	t.Parallel()

	tt := map[string]struct {
		capacity int64
		expected uint64
	}{
		"zero capacity":         {capacity: 0, expected: 0},
		"exactly one block":     {capacity: 512, expected: 1},
		"partial block":         {capacity: 513, expected: 2},
		"multiple full blocks":  {capacity: 3 * 512, expected: 3},
		"blocks with remainder": {capacity: 2*512 + 1, expected: 3},
	}

	for name, tc := range tt {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			if got := bytesToBlocks(tc.capacity); got != tc.expected {
				t.Errorf("expected %dB to be %d blocks, got %d", tc.capacity, tc.expected, got)
			}
		})
	}
}
