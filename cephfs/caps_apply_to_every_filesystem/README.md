# MDS caps for one filesystem apply to every filesystem

## Defect

MDS caps such as `allow r fsname=a, allow rw fsname=b` should make `a`
read-only (Ceph Tracker 72167). In
[19.2.4](https://github.com/ceph/ceph/blob/v19.2.4/src/mds/MDSAuthCaps.cc),
`MDSAuthCaps::is_capable` goes through all clauses without comparing their
`fsname`, so the `rw` clause for `b` also allows a write on `a`.
[19.2.5](https://github.com/ceph/ceph/blob/v19.2.5/src/mds/MDSAuthCaps.cc)
passes the name of the filesystem and skips clauses for another one. Tentacle
20.2.4 has the correction too.

MDS caps accept `fsname` since
[Pacific 16.2.0](https://github.com/ceph/ceph/blob/v16.2.0/src/mds/MDSAuthCaps.cc),
and that release already ignores it when it checks an access. This statement
comes from the source. The experiment does not run that release.

## Procedure

Run `./experiment run cephfs/caps_apply_to_every_filesystem` on a Linux Docker
host. The cluster and all clients use the same Ceph image, including its Python
libcephfs. No host mount is needed.

One cluster has the filesystems `fs-a` and `fs-b`. Each case has a client
without an administrator key and a directory of its own on both filesystems, in
which everybody may write. The OSD caps of every client allow writes to both
filesystems, so only the MDS can refuse one.

1. The control has a clause that allows reads of `fs-a` and no other clause.
2. The other cases also have a clause that allows writes to the other
   filesystem. Each filesystem is the read-only one once in either order of the
   clauses.

The client mounts the filesystem that it may only read, reads a file, creates
one and makes a directory. Then it does the same on the other filesystem.

## Result

If the client can create the file and the directory on the filesystem that it
may only read, the result is `REPRODUCED`. `EACCES` for both means
`NOT_REPRODUCED`. All cases with the trigger must give the same result. In the
control, both must give `EACCES` and the mount of the other filesystem `EPERM` on
every version. In the other cases all operations on the other filesystem must
succeed. Anything else fails the test.
