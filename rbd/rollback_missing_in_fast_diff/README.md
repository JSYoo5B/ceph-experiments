# Fast diff after a rollback of an image

## Defect

A fast diff lists the objects of an image that changed between two snapshots. It reads only the
object maps, which mark each object as changed or unchanged since the snapshot before. After a
rollback it can miss changed objects (Ceph Tracker 82974). An incremental backup or a mirror
that uses it keeps the data from before the rollback, without an error.

The rollback copies the object map of its snapshot to the image. If an object did not change
between this snapshot and the one before it, the map marks it as unchanged. The rollback has
changed the object, but the mark stays. This is in `SnapshotRollbackRequest::send_write_map` in
[v21.2.2 SnapshotRollbackRequest.cc](https://github.com/ceph/ceph/blob/v21.2.2/src/librbd/object_map/SnapshotRollbackRequest.cc).

All releases from Quincy to Umbrella have the defect, and none has a correction.
[experiment.json](experiment.json) lists the comparison set.

## Procedure

```sh
./experiment run rbd/rollback_missing_in_fast_diff
```

One cluster with an image for each case. An image has four objects of data. The snapshots
`first` and `second` have the same data, and `changed` has other data in all four objects. The
test rolls the image back, creates the snapshot `rolled-back` and lists the changes since
`changed`.

1. As the control, the rollback goes to `first`. Its object map marks the objects as changed, so
   the fast diff is right.
2. The trigger is a rollback to `second`, whose object map marks them as unchanged.

In both cases a diff without `--whole-object`, which asks the OSDs, must list all data.

## Result

- `REPRODUCED`: after the rollback to `second` the fast diff lists nothing. It lists all data
  after a rebuild of the object map of `rolled-back`.
- `NOT_REPRODUCED`: the fast diff lists all data.

Any other size fails the run.

## Not covered

- The mirroring of a rolled back image.
- The other two defects of Ceph Tracker 84713: a lost mark of an invalid object map, and a
  rollback that stops halfway.
