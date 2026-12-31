# Start of an MDS rank when the object of a directory with open files is missing

## Defect

An MDS keeps a list of the files that clients have open. The MDS that takes over its rank
opens these files again in the state `up:rejoin`, and for this it looks up their names in
the directories. If the object of such a directory is missing, the affected versions never
finish the lookup (Ceph Tracker 79454). The rank stays in `up:rejoin`, and the filesystem
serves no client. One lost directory thus stops the whole filesystem.

The lookup waits for single names in `CDir::fetch_keys`. `CDir::go_bad`, which handles the
missing object in
[v20.2.6 CDir.cc](https://github.com/ceph/ceph/blob/v20.2.6/src/mds/CDir.cc), wakes only
those who wait for the complete directory.
[v21.2.1](https://github.com/ceph/ceph/blob/v21.2.1/src/mds/CDir.cc) wakes both with an
error.

Reef has the defect from 18.2.0, with the first version of `fetch_keys`. Quincy reads
complete directories and does not have it. Squid is corrected in 19.2.9 and Umbrella in
21.2.1. Reef and Tentacle have no release with the correction.
[experiment.json](experiment.json) lists the comparison set.

## Procedure

```sh
./experiment run cephfs/takeover_stuck_when_directory_object_missing
```

Each case has a cluster with one OSD, one MDS and no standby. A client creates 50 files in
a new directory and ends without closing them. The test flushes the journal of the MDS, so
the directory has its object and the list has the open files. It then fails the
filesystem, and lets the MDS take the rank again.

1. As the control, all objects are there. The rank must become active without damage.
2. The trigger is the same start after the test has removed the object of the directory.

The MDS first waits 45 seconds for the lost client. A state that lasts two minutes counts
as final.

## Result

- `REPRODUCED`: the rank stays in `up:rejoin`.
- `NOT_REPRODUCED`: the rank becomes active, and the directory is in its list of damages.
- Any other final state, or other damage, fails the run.

## Not covered

How the object gets lost, and the repair of the directory. The test removes the object
itself.
