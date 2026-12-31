# Removal of a subvolume with a deep directory tree

## Defect

`ceph fs subvolume rm` moves a subvolume to a trash directory, and the manager
deletes the files later. In the affected versions this fails if directories are
nested about a thousand levels deep (Ceph Tracker 71648). The removed data stays
and its space is never freed.

`Trash.purge` in
[v20.2.2 trash.py](https://github.com/ceph/ceph/blob/v20.2.2/src/pybind/mgr/volumes/fs/operations/trash.py)
calls a function for each directory from the one for its parent. Python allows 1000
nested calls and raises a `RecursionError` beyond this.
[v20.2.3](https://github.com/ceph/ceph/blob/v20.2.3/src/pybind/mgr/volumes/fs/operations/trash.py)
goes through the tree without a recursion.

Quincy, Reef and Squid have no correction. Tentacle is corrected in 20.2.3, and
Umbrella has the correction from its first release.
[experiment.json](experiment.json) lists the comparison set.

## Procedure

```sh
./experiment run cephfs/deep_tree_subvolume_purge_stuck
```

Each case has a cluster of its own with one OSD, one manager and one filesystem,
because a purge that fails leaves its data in the trash and its error in the log.

1. As the control, a subvolume with 100 nested directories and a file in the last
   one is removed.
2. The trigger is the same with 1200 nested directories.
3. In both cases the test looks at the trash directory for at most four minutes and
   searches the log of the manager for a `RecursionError`.

## Result

The control must leave the trash empty and the log without the error. With 1200
directories the results mean:

- `REPRODUCED`: the subvolume is still in the trash, and the log has the error.
- `NOT_REPRODUCED`: the trash is empty, and the log has no such error.
- Any other combination fails the run.

## Not covered

The space that the data takes in the pool, and a restart of the manager, which
tries the purge again.
