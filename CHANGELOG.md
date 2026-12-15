# Table of Contents

- [1.0.1](#101)
- [1.0.0](#100)
- [Before 1.0.0](#versions-released-before-100)

## Unreleased

<!-- Group entries under: Highlights, Upgrade requirements, Deprecations, Features & Enhancements,
     Bug fixes, Other changes, Dependencies. Omit the sections that don't apply. -->

### Features & Enhancements

- Online volume expansion is now supported and can be enabled by setting `allowVolumeExpansion: true` on the
  `StorageClass`. The new `csi-resizer` sidecar deployed with the driver marks claims for expansion, and kubelet
  calls `NodeExpandVolume` on the node owning the volume, where the size of the underlying XFS project quota is
  raised. Existing volumes created with the previous version of the driver can be expanded as well.
  If an expansion exceeds the node's available capacity, retry with a smaller request that fits on the node
  but is still larger than the volume's current capacity.
  [#168](https://github.com/scylladb/local-csi-driver/pull/168)

### Bug fixes

- Volume quota restore no longer fails on driver startup when a volume directory is missing, the volume is
  skipped instead.
  [#168](https://github.com/scylladb/local-csi-driver/pull/168)
- XFS quota limits are now rounded up to full 512B blocks, so they're no longer lower than the requested volume size.
  [#168](https://github.com/scylladb/local-csi-driver/pull/168)
- The volume limit is now restored if deleting the volume state fails.
  [#168](https://github.com/scylladb/local-csi-driver/pull/168)
- Volume state files are now written atomically, leaving the previous state file in place when a write fails,
  instead of leaving a potentially corrupted state file behind.
  [#168](https://github.com/scylladb/local-csi-driver/pull/168)

### Dependencies

- Kubernetes dependencies were updated to 1.37.
  [#140](https://github.com/scylladb/local-csi-driver/pull/140)

## [1.0.1](https://github.com/scylladb/local-csi-driver/releases/tag/v1.0.1)

Release date: 2026-08-04

### Other changes

- The `Dockerfile` now includes the `/licenses` directory and sets image labels explicitly, so it can be certified for
  the Red Hat ecosystem catalog.
  [#132](https://github.com/scylladb/local-csi-driver/pull/132)

## [1.0.0](https://github.com/scylladb/local-csi-driver/releases/tag/v1.0.0)

Release date: 2026-07-31

### Highlights

- Local Volume Provisioner is no longer experimental. The experimental notice has been removed from the project.
  [#120](https://github.com/scylladb/local-csi-driver/pull/120)

### Upgrade requirements

- The provisioner's `ClusterRole` now requires the `patch` verb on `persistentvolumes`, needed by the
  `HonorPVReclaimPolicy` feature that `csi-provisioner` v5 enables unconditionally. Applying the manifests shipped in
  `deploy/kubernetes` grants it automatically; if you manage the provisioner's RBAC yourself, grant it before
  upgrading, or provisioning will fail with a permission error.
  [#127](https://github.com/scylladb/local-csi-driver/pull/127)

### Bug fixes

- Fixed volume publishing failing when the parent directories of the target path did not already exist on the node,
  which could leave pods waiting indefinitely for their volumes to be mounted.
  [#111](https://github.com/scylladb/local-csi-driver/pull/111)

### Dependencies

- The CSI sidecars were updated: `csi-node-driver-registrar` from `v2.6.3` to `v2.17.0`, `livenessprobe` from `v2.8.0`
  to `v2.19.0` and `csi-provisioner` from `v3.3.0` to `v5.3.0`.
  [#127](https://github.com/scylladb/local-csi-driver/pull/127)
- Kubernetes dependencies were updated to 1.36.
  [#124](https://github.com/scylladb/local-csi-driver/pull/124)
- Go was updated to 1.26.
  [#122](https://github.com/scylladb/local-csi-driver/pull/122)
- The base image was updated to UBI 9.7.
  [#118](https://github.com/scylladb/local-csi-driver/pull/118)
- Kubernetes staging module versions are now resolved to exact versions, so builds no longer pick up floating patch
  releases.
  [#115](https://github.com/scylladb/local-csi-driver/pull/115)

## Versions released before 1.0.0

For versions released before 1.0.0, the changelog information can be found in
[GitHub Releases](https://github.com/scylladb/local-csi-driver/releases) as a list of pull requests grouped by category
that went into a release.
