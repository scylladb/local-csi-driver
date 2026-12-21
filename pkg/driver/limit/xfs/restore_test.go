// Copyright (c) 2023 ScyllaDB.

package xfs

import (
	"testing"

	"github.com/scylladb/local-csi-driver/pkg/driver/volume"
)

func TestRestoreVolumeQuotaSkipsMissingDirectory(t *testing.T) {
	t.Parallel()

	xl := &xfsLimiter{volumesDir: t.TempDir()}
	// Deletion was interrupted after removing the directory but before deleting the state.
	vs := volume.VolumeState{ID: "volume-1", LimitID: 1, Size: 4096}
	if err := xl.restoreVolumeQuota(vs); err != nil {
		t.Fatalf("restoring a missing volume must not block driver startup: %v", err)
	}
}
