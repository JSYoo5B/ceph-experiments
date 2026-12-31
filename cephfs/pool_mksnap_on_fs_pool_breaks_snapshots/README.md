# CephFS snapshots after a snapshot of the data pool

## Defect

`ceph osd pool mksnap` creates a snapshot of a whole pool. The affected versions accept
the data pool of a CephFS filesystem. From then on CephFS snapshots return data that was
written after them (Ceph Tracker 59552).

A pool has either its own snapshots or those that clients manage, as CephFS does. For a
pool with own snapshots `PrimaryLogPG` in
[v17.2.6 PrimaryLogPG.cc](https://github.com/ceph/ceph/blob/v17.2.6/src/osd/PrimaryLogPG.cc)
ignores the snapshots that a client sends with a write and does not keep the old data.
The monitor in
[v17.2.7 OSDMonitor.cc](https://github.com/ceph/ceph/blob/v17.2.7/src/mon/OSDMonitor.cc)
refuses the command for the pool of a filesystem.

Quincy is corrected in 17.2.7, and Reef has the correction from its first release.
[experiment.json](experiment.json) lists the comparison set.

## Procedure

```sh
./experiment run cephfs/pool_mksnap_on_fs_pool_breaks_snapshots
```

One cluster with one OSD, one MDS and one filesystem. The test writes 4 MiB to a file,
creates a CephFS snapshot of its directory, overwrites the file and reads the file in the
snapshot. Each of these steps uses a new mount.

1. As the control, this is done before the pool has a snapshot. The snapshot must have
   the first data.
2. The trigger is `ceph osd pool mksnap` for the data pool, and the same in another
   directory.

## Result

- `REPRODUCED`: the command succeeds, and the snapshot has the second data.
- `NOT_REPRODUCED`: the command fails with `EOPNOTSUPP`, and the snapshot has the first
  data.
- Any other combination fails the run.

## Not covered

Snapshots that exist before the command, and how to repair such a filesystem.
