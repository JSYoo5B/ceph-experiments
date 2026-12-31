# CephFS shutdown with ephemeral pins

## Defect

The attribute `ceph.dir.pin.distributed` spreads the children of a directory over
the active MDS ranks by a hash. `ceph fs set <filesystem> down true` stops all
ranks of a filesystem in order. In the affected versions this aborts the MDSs if
such pins are in use, and the shutdown never ends (Ceph Tracker 76059).

The shutdown sets the number of ranks to 0. `MDCache::hash_into_rank_bucket` in
[v19.2.8 MDCache.cc](https://github.com/ceph/ceph/blob/v19.2.8/src/mds/MDCache.cc)
asserts that the rank of a pin is below this number, which no rank is.
[v19.2.9](https://github.com/ceph/ceph/blob/v19.2.9/src/mds/MDCache.cc) returns
that there is no rank.

Quincy and Reef have no correction. Squid is corrected in 19.2.9 and Tentacle in
20.2.3, and Umbrella has the correction from its first release.
[experiment.json](experiment.json) lists the comparison set.

## Procedure

```sh
./experiment run cephfs/fs_down_with_ephemeral_pins_aborts_mds
```

Each case has a cluster of its own with two OSDs and one filesystem with two active MDSs
and a standby, because an MDS can abort. A program makes 16 directories with a file each.

1. As the control, the filesystem without pins must go down, with all MDSs running, and
   come back with its data.
2. In the other case the attribute is set on the parent of the directories. The test waits
   until both ranks have fragments of the parent directory, which the MDS splits for this.
3. The trigger is `ceph fs set <filesystem> down true`. The test waits at most
   three minutes until no rank is left or an MDS ended.
4. If the filesystem went down, it must come back with `down false`, and all files must
   have their data.

## Result

With pins the results mean:

- `REPRODUCED`: at least one MDS ended with the failed assertion about the rank,
  and the filesystem still has a rank that did not stop.
- `NOT_REPRODUCED`: all ranks stopped, all MDSs run, and the filesystem came back
  with its data. The test reads the MDSs again after that.
- Any other failed MDS and a shutdown that does not end fail the run.

## Not covered

Random ephemeral pins (`ceph.dir.pin.random`), which use the same function, and
the way to repair a filesystem whose MDSs aborted.
