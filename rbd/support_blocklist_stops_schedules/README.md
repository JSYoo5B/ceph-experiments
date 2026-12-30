# Mirror snapshot schedule after a blocklisted manager client

## Defect

The manager module `rbd_support` makes the scheduled mirror snapshots of RBD
images with a RADOS client of its own. If this client is put on the blocklist, for
example after a network failure, it can never work again. The affected versions do
not notice this. The schedule stops while the cluster looks normal, until the
manager starts again (Ceph Tracker 56724).

[v17.2.6 module.py](https://github.com/ceph/ceph/blob/v17.2.6/src/pybind/mgr/rbd_support/module.py)
connects once.
[v17.2.7](https://github.com/ceph/ceph/blob/v17.2.7/src/pybind/mgr/rbd_support/module.py)
has a thread that waits for the error of a blocklisted client, connects again and
starts the schedules and the queue of tasks anew.

Quincy is corrected in 17.2.7, and Reef has the correction from its first
release. [experiment.json](experiment.json) lists the comparison set.

## Procedure

```sh
./experiment run rbd/support_blocklist_stops_schedules
```

One cluster with one OSD, one manager and an image with snapshot mirroring and a
schedule of one minute. The pool has a peer that does not exist, because a mirror
snapshot needs one. The test reads the highest ID of a mirror snapshot, which
grows with every new one.

1. As a control, the schedule must make two snapshots.
2. The trigger puts the clients of the active manager in `ceph mgr dump` on the
   blocklist. This hits all modules with a client: 17.2.6 does not say which
   client belongs to which module.
3. The test waits 10 seconds for a snapshot that began before, and then counts for
   five minutes.
4. As a control, the schedule must make two snapshots after a restart of the
   manager container. `ceph mgr fail` is not enough here: without another manager
   the same process can become active again.

## Result

- `REPRODUCED`: there was no new snapshot in the five minutes.
- `NOT_REPRODUCED`: the ID grew by at least two.
- A manager that started again in the five minutes, and an ID that grew only by
  one, fail the run.

## Not covered

The other parts of the module: the queue of tasks, trash purge schedules and
performance queries. The image is not replicated to another cluster.
