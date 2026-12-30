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
of three directories the test creates 130 snapshots with the names of old scheduled ones.
It adds a schedule for every minute with a retention and waits for the second new
snapshot. The module makes this one after the first pass of the retention.

1. As the first control, a retention of 10 snapshots must delete the surplus. The limit is
   200 in the section `global`, which the manager also reads.
2. As the second control, a retention of 150 snapshots must leave all old ones with the
   same limit.
3. The trigger is a retention of 150 snapshots with the limit only in the section `mds`.

The test asks the MDS and the active manager for their own limit before each step. The one
of the manager must be 200 for the controls and 100, the default, for the trigger.

## Result

- `REPRODUCED`: old snapshots are gone, and the directory has 99 or 100 in total.
- `NOT_REPRODUCED`: all old snapshots are left.
- Any other number fails the run.

## Not covered

Other periods of the retention, and 17.2.0 to 17.2.6 and 18.2.0, which keep at most 50
snapshots whatever the limit is.
