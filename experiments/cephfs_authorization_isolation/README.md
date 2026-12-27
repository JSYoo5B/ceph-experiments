# Reading a CephFS snapshot after deleting a live directory

Run `go run ./cmd/experiment run cephfs_authorization_isolation` on a Linux
Docker host with Go 1.26 or newer. The cluster and both clients use the same
Ceph image, including its Python libcephfs binding. No host mount is needed.

## Why the path matters

A client confined to `/dir1` should still be able to read a file saved in a
snapshot of that directory after it removes the live child directory.
In [Squid 19.2.2](https://github.com/ceph/ceph/blob/v19.2.2/src/mds/SessionMap.cc),
`Session::check_access` uses the saved original path when the inode's
immediate parent is an MDS stray directory. For a file inside a deleted
directory, the stray directory is one level higher. Checking the resulting
internal path against the client's path restriction can deny the snapshot
read. [Squid 19.2.3](https://github.com/ceph/ceph/blob/v19.2.3/src/mds/SessionMap.cc)
also checks this grandparent and uses the deleted directory's saved path
(Ceph Tracker 66828). The comparison includes Tentacle 20.2.4.
The first affected release is unknown.

## Procedure and verdict

1. The fixture creates a file under `/dir1/child`, flushes it and takes the
   `before-delete` snapshot of `/dir1`. It also creates an empty sibling
   directory, `/dir2`.
2. A client with read/write MDS access restricted to `/dir1` reads the live
   file and the snapshot copy and checks the snapshot size. On each of the
   two probe invocations, mounts of `/` and `/dir2` must first return
   `EPERM`. A successful mount stops the test immediately.
3. On a fresh mount the same client unlinks the file, removes the live
   child directory and verifies that opening the live file yields `ENOENT`.
   It then opens the saved file and checks its size again.

For `snapshot-of-a-deleted-directory`, both snapshot open and stat returning
`EACCES` after deletion mean `REPRODUCED`. The original bytes and size mean
`NOT_REPRODUCED`. A failed control, mixed result, changed data or other
error fails the test without a verdict. The disposable cluster is removed
even on failure.

This test uses one filesystem and one restricted identity. It does not
exercise multi-filesystem permissions or subvolume namespace isolation.
