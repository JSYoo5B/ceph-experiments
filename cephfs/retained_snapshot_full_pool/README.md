# Retaining a CephFS snapshot when the cluster is full

## Defect

A failed `ceph fs subvolume rm --retain-snapshots` should leave the live
subvolume and its snapshots accessible. On Squid 19.2.0 through 19.2.6 and
Tentacle 20.2.0, the volumes module moves the live incarnation to trash
before flushing the new metadata. If that flush runs out of space,
`.meta` still points to a directory that no longer exists. Even when the
snapshot bytes survive, volumes commands can no longer open the subvolume
(Ceph Tracker 67330).

In Ceph `src/pybind/mgr/volumes/fs/operations/versions/subvolume_v2.py`,
the [first v2 implementation](https://github.com/ceph/ceph/blob/9770d2699859a72864e21cef5a75d0030294a64d/src/pybind/mgr/volumes/fs/operations/versions/subvolume_v2.py#L301-L310)
already uses that order. There is no earlier v2 control. Compare
`SubvolumeV2.remove` in v16.2.0, v19.2.6 and v20.2.0 with v19.2.7 and
v20.2.1, which flush the retained state before moving the directory.

## Procedure

From the repository root on a Linux Docker host, run

```sh
./experiment run cephfs/retained_snapshot_full_pool
```

Each image supplies a disposable cluster, filesystem and client with Python
libcephfs. The test changes cluster-wide thresholds. It needs access to the
OSD admin sockets inside the containers and no host CephFS mount.

1. Write a 256 KiB file in a default-group subvolume, take a snapshot, then
   overwrite the live file. Require that `info`, both getpath commands and the
   complete v2 descriptor agree, and read the distinct contents through libcephfs.
2. Lower nearfull, backfillfull and full ratios to 0.0001, 0.0002 and 0.0003.
   Require `OSD_FULL`, a full flag on every pool and that map epoch or later
   on every OSD. Attempt removal with snapshot retention. Require a write
   or fsync failure with `ENOSPC`, either directly or as `cephfs.NoSpace`
   in the metadata flush traceback wrapped by `EINVAL`.
3. Restore and read back the original ratios and wait for fullness warnings
   to clear. On a fresh mount, compare the directory, metadata and files
   with those from before the removal. Query both paths and subvolume info,
   then retry the removal.

## Result

- `REPRODUCED` requires the state that the defect leaves: the metadata still
  names the live directory as complete, but the directory and its file are gone.
  `info`, both getpath commands and the retry fail with `ENOENT`, while the
  snapshot still has its content at its old path.
- `NOT_REPRODUCED` requires unchanged live and snapshot access after the
  failure. The retry must leave `snapshot-retained` in both info and
  metadata, an empty metadata path, `ENOENT` for live getpath and the same
  snapshot path and content.
- Any other state fails the test without a verdict, such as an unrelated error,
  a changed content, a retry that does not retain the snapshot, a missing
  observation or a removal that does not fail for the full cluster.

After a clean retry the test removes the last snapshot and checks that the
subvolume disappears. Cleanup restores the ratios even on failure and
terminates the entire cluster, including any inaccessible subvolume.

## Not covered

The test does not fill disks with real data, exercise pool quotas, clone
snapshots or wait for asynchronous trash purging.
