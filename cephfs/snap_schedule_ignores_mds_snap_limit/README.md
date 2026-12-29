# Retention of scheduled snapshots with a raised limit

## Defect

The MDS allows `mds_max_snaps_per_dir` snapshots of a directory, 100 by default. The
module `snap_schedule` of the manager keeps one less than this limit, even if the
retention of a schedule asks for more. If the limit is raised in the section `mds`, the
affected versions do not notice it and delete snapshots that should be kept (Ceph Tracker
65895).

`prune_snapshots` in
[v18.2.4 schedule_client.py](https://github.com/ceph/ceph/blob/v18.2.4/src/pybind/mgr/snap_schedule/fs/schedule_client.py)
reads the option as it is for the manager.
[v18.2.5](https://github.com/ceph/ceph/blob/v18.2.5/src/pybind/mgr/snap_schedule/fs/schedule_client.py)
reads it as it is for the MDS.

Quincy has no correction. Reef is corrected in 18.2.5 and Squid in 19.2.4.
[experiment.json](experiment.json) lists the comparison set.

## Procedure

```sh
./experiment run cephfs/snap_schedule_ignores_mds_snap_limit
```

One cluster with one OSD, one MDS, one filesystem and the module `snap_schedule`. For each
of two directories the test creates 130 snapshots with the names of old scheduled ones. It
adds a schedule for every minute with a retention of 150 snapshots and waits for the
second new snapshot, so that at least one pass of the retention has ended.

1. As the control, the limit is 200 in the section `global`, which the manager also reads.
   All old snapshots must be left.
2. The trigger is the same with the limit only in the section `mds`. The test asks the MDS
   for its limit before each step.

## Result

- `REPRODUCED`: old snapshots are gone, and the directory has 99 or 100 in total.
- `NOT_REPRODUCED`: all old snapshots are left.
- Any other number fails the run.

## Not covered

Other periods of the retention, and versions before 17.2.7 and 18.2.1, which keep at most
50 snapshots whatever the limit is.
