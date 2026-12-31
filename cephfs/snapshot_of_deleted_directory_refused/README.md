# A snapshot of a deleted directory is refused to a path-restricted client

## Defect

A client confined to `/dir1` should still read a file in a snapshot of `/dir1`
after it removes the live directory of the file (Ceph Tracker 66828). In
[19.2.2](https://github.com/ceph/ceph/blob/v19.2.2/src/mds/SessionMap.cc),
`Session::check_access` uses the saved original path only when the immediate
parent of the inode is an MDS stray directory. For a file inside a deleted
directory, the stray directory is one level higher. The check then compares an
internal path with the client's path and refuses the read.
[19.2.3](https://github.com/ceph/ceph/blob/v19.2.3/src/mds/SessionMap.cc) also
looks at the grandparent and uses the saved path of the deleted directory.
Tentacle 20.2.4 has the correction too.

[Luminous 12.2.0](https://github.com/ceph/ceph/blob/v12.2.0/src/mds/SessionMap.cc)
already has the incomplete check. This statement comes from the source. The
experiment does not run that release.

## Procedure

Run `./experiment run cephfs/snapshot_of_deleted_directory_refused` on a Linux
Docker host. The cluster and the client use the same Ceph image, including its
Python libcephfs. No host mount is needed.

1. The administrator writes `/dir1/child/file`, takes the snapshot
   `before-delete` of `/dir1` and makes an empty `/dir2`.
2. A client without an administrator key has MDS caps for the path `/dir1`.
   Its mounts of `/` and `/dir2` must give `EPERM`. It must read the live file
   and the copy in the snapshot with the right content and size.
3. The client deletes the file and `/dir1/child`. Opening the live file must
   give `ENOENT`.
4. The client opens, reads and stats the copy in the snapshot again.

Every step uses a new mount.

## Result

`EACCES` from both the open and the stat of the copy means `REPRODUCED`. The
original content and size mean `NOT_REPRODUCED`. Anything else fails the test.
