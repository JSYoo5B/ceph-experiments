# Writes with MDS capabilities for one user ID

## Defect

The MDS capabilities of a key can be limited to a user ID. With such a key the affected
versions lose what a client writes to a new file (Ceph Tracker 57154). The client sees no
error, but the file is empty for everyone else.

A client reports the new size of a file when it gives its capabilities back. For this
report `Locker::_do_cap_update` in
[v18.2.2 Locker.cc](https://github.com/ceph/ceph/blob/v18.2.2/src/mds/Locker.cc)
compares the user ID again. A client in user space does not send one for writes, so the
MDS drops the report.
[v18.2.4](https://github.com/ceph/ceph/blob/v18.2.4/src/mds/Locker.cc) does not have this
check.

Quincy has no correction. Reef is corrected in 18.2.4, and Squid has the correction from
its first release.
[experiment.json](experiment.json) lists the comparison set.

## Procedure

```sh
./experiment run cephfs/uid_restricted_caps_lose_writes
```

One cluster with one OSD, one MDS and one filesystem. The cases share it, because each has a
directory of the user 1000 and a key of its own that may write there. The keys stay in the
container, and the clients use the Python binding of libcephfs.

1. As the control, a client of the user 1000 with a key without a user ID writes 1 MiB to a
   new file and unmounts.
2. The trigger is the same with a key for the user ID 1000.
3. In both cases a client with the administrator's key then reads the file.

## Result

- `REPRODUCED`: the file of the key for the user ID is empty.
- `NOT_REPRODUCED`: this file has its data.
- An error of a writer, a file with another length or other data, and a file of the control
  without its data fail the run.

## Not covered

The kernel client, capabilities with `root_squash`, and changes to an existing file.
