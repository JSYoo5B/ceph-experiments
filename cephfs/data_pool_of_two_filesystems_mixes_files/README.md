# Data pool of one filesystem added to another one

## Defect

CephFS names the objects of a file after its inode number, and each filesystem numbers its
files on its own. Two filesystems with the same data pool therefore write different files
to the same objects. The affected versions let `ceph fs add_data_pool` add a pool that
another filesystem already uses (Ceph Tracker 54111). A file then has the content of a
file of the other filesystem.

`_check_pool` in
[v17.2.8 FSCommands.cc](https://github.com/ceph/ceph/blob/v17.2.8/src/mon/FSCommands.cc)
does not look at the other filesystems.
[v18.2.0](https://github.com/ceph/ceph/blob/v18.2.0/src/mon/FSCommands.cc) refuses such a
pool.

Reef has the correction from 18.2.0 and Squid from 19.2.0. Quincy has none.
[experiment.json](experiment.json) lists the comparison set.

## Procedure

```sh
./experiment run cephfs/data_pool_of_two_filesystems_mixes_files
```

Each case has a cluster of its own with one OSD and the filesystems `fs-a` and `fs-b`,
each with one MDS and no standby. The test adds a pool to `fs-a` and makes a directory
whose files have their data in it. It creates files in this directory and in `fs-b` until
one of each have the same inode number. It writes to the one of `fs-a` first and then to
the one of `fs-b`, and reads both with new clients.

1. As the control, the added pool is new. Both files must keep their contents.
2. The trigger adds the data pool of `fs-b`.

## Result

- `REPRODUCED`: the pool is added, and the file of `fs-a` has the content of the file of
  `fs-b`.
- `NOT_REPRODUCED`: the monitors refuse the pool because `fs-b` uses it.
- Another reason for the refusal, or any other content, fails the run.

## Not covered

`ceph fs new` with a pool of another filesystem, and shared metadata pools.
