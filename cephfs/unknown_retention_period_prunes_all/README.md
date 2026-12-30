# Retention with an unknown period

## Defect

The module `snap_schedule` of the manager takes snapshots of CephFS directories. A
retention names a period by a letter, such as `h` for hours, and how many snapshots to
keep. The affected versions accept any letter. If the only retention of a directory has an
unknown one, the module keeps nothing and deletes all scheduled snapshots (Ceph Tracker
72131).

`parse_retention` in
[v20.2.2 schedule.py](https://github.com/ceph/ceph/blob/v20.2.2/src/pybind/mgr/snap_schedule/fs/schedule.py)
accepts every letter, and `get_prune_set` in `schedule_client.py` ignores those it does
not know.
[v20.2.3](https://github.com/ceph/ceph/blob/v20.2.3/src/pybind/mgr/snap_schedule/fs/schedule.py)
accepts only the known ones.

Quincy and Reef have no correction. Squid is corrected in 19.2.5 and Tentacle in 20.2.3.
[experiment.json](experiment.json) lists the comparison set.

## Procedure

```sh
./experiment run cephfs/unknown_retention_period_prunes_all
```

One cluster with one OSD, one MDS, one filesystem and the module `snap_schedule`. Each of
two directories gets five snapshots with the names of old scheduled ones, another snapshot
with the name `manual`, and a schedule for every minute.

1. As the control, one directory gets the retention `10n`, which keeps the ten newest
   snapshots.
2. The trigger is the retention `2T` for the other directory. There is no period `T`.
3. The test waits until both schedules have added three snapshots after that, so that one
   pass with the retention has ended, and reads the names. All old snapshots of the first
   directory must be left, and `manual` in both.

## Result

- `REPRODUCED`: the module accepts `2T`, and all old scheduled snapshots are gone.
- `NOT_REPRODUCED`: the module refuses `2T` as an invalid retention, and all old snapshots
  are left.
- Any other combination, and any other error of the command, fail the run.

## Not covered

A retention that has both known and unknown periods.
