# MDS restart after a split of the root directory

## Defect

An MDS can split a large directory into fragments, and an administrator can do so
with a command. The affected versions also do it with the root directory of a
filesystem. The filesystem still works, but the next MDS that starts does not
become active (Ceph Tracker 72043).

At its start the MDS opens the root as a directory with one fragment, for example
in `MDCache::open_root` in
[v20.2.6 MDCache.cc](https://github.com/ceph/ceph/blob/v20.2.6/src/mds/MDCache.cc).
`MDCache::can_fragment` in
[v21.2.0](https://github.com/ceph/ceph/blob/v21.2.0/src/mds/MDCache.cc) refuses the
root.

Quincy, Reef, Squid and Tentacle have no correction, and Umbrella has it from its
first release. [experiment.json](experiment.json) lists the comparison set.

## Procedure

```sh
./experiment run cephfs/root_dirfrag_split_mds_stuck
```

One cluster with one OSD and a filesystem with one MDS. The root and the directory
`/dir` have ten files each. `mds_bal_merge_size` is 0, because the MDS would merge
such small fragments again after a few seconds.

1. As controls, the MDS is restarted without a split and after a split of `/dir`
   into two fragments. It must become active both times, and all files must have
   their data.
2. The trigger is `dirfrag split` for the root, followed by `flush journal`. The
   test reads the number of fragments.
3. The MDS is restarted. It gets three minutes to become active.

## Result

- `REPRODUCED`: the root had two fragments, and the MDS did not become active.
- `NOT_REPRODUCED`: the MDS became active, and all files have their data.
- An MDS that does not come back without a split of the root and missing files fail
  the run.

## Not covered

A repair of the filesystem, and a split that the balancer of the MDS starts.
