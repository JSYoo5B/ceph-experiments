# CephFS authorization and data isolation between filesystems and subvolumes

## Defect

A service that gives each tenant a filesystem, a path or a subvolume relies on
Ceph to keep the tenants apart. The experiment checks three independent
defects in that isolation. Each has its own result.

| Defect | Squid releases with it | First Squid release without it |
| --- | --- | --- |
| `caps-per-filesystem` | before 19.2.5 | 19.2.5 |
| `snapshot-of-a-deleted-directory` | before 19.2.3 | 19.2.3 |
| `same-named-subvolumes` | before 19.2.4 | 19.2.4 |

`experiment.json` runs the release on each side of every boundary and Tentacle
20.2.4, which has all three corrections. An image is `affected` while it has
at least one of the defects. No version from before the defects is known:

- MDS caps accept `fsname` since
  [Pacific 16.2.0](https://github.com/ceph/ceph/blob/v16.2.0/src/mds/MDSAuthCaps.cc),
  and that release already ignores it when it checks an access.
- [Luminous 12.2.0](https://github.com/ceph/ceph/blob/v12.2.0/src/mds/SessionMap.cc)
  already has the incomplete stray check.
- [Nautilus 14.2.4](https://github.com/ceph/ceph/blob/v14.2.4/src/pybind/mgr/volumes/fs/subvolspec.py)
  already derives the namespace from the subvolume name alone.

These three statements come from the source. The experiment does not run those
releases.

### Mechanisms

**Caps per filesystem** (Ceph Tracker 72167). MDS caps such as
`allow r fsname=a, allow rw fsname=b` should make `a` read-only. In
[19.2.4](https://github.com/ceph/ceph/blob/v19.2.4/src/mds/MDSAuthCaps.cc),
`MDSAuthCaps::is_capable` goes through all clauses without comparing their
`fsname`, so the `rw` clause for `b` also allows a write on `a`.
[19.2.5](https://github.com/ceph/ceph/blob/v19.2.5/src/mds/MDSAuthCaps.cc)
passes the name of the filesystem and skips clauses for another one.

**Snapshot of a deleted directory** (Ceph Tracker 66828). A client confined to
`/dir1` should still read a file in a snapshot of `/dir1` after it removes the
live directory of the file. In
[19.2.2](https://github.com/ceph/ceph/blob/v19.2.2/src/mds/SessionMap.cc),
`Session::check_access` uses the saved original path only when the immediate
parent of the inode is an MDS stray directory. For a file inside a deleted
directory, the stray directory is one level higher. The check then compares an
internal path with the client's path and refuses the read.
[19.2.3](https://github.com/ceph/ceph/blob/v19.2.3/src/mds/SessionMap.cc) also
looks at the grandparent and uses the saved path of the deleted directory.

**Same-named subvolumes** (Ceph Tracker 70668). A namespace-isolated subvolume
keeps its file data in its own RADOS namespace, and the OSD caps of its
clients name that namespace. In
[19.2.3](https://github.com/ceph/ceph/blob/v19.2.3/src/pybind/mgr/volumes/fs/operations/versions/subvolume_base.py)
the namespace contains the subvolume name but not its group. Two subvolumes
with one name in different groups share it, and a client of one can read the
objects of the other through librados.
[19.2.4](https://github.com/ceph/ceph/blob/v19.2.4/src/pybind/mgr/volumes/fs/operations/versions/subvolume_base.py)
adds the group to the namespace.

## Procedure

Run `go run ./cmd/experiment run cephfs/authorization_isolation` on a Linux
Docker host with Go 1.26 or newer. The cluster and all clients use the same
Ceph image, including its Python libcephfs and librados bindings. No host
mount is needed.

One cluster has the filesystems `iso-a` and `iso-b` with one MDS each. Every
defect has its own identities, and their clients hold no administrator key.

### `caps-per-filesystem`

1. The administrator creates a world-writable `/shared` with a seed file on
   both filesystems.
2. One identity gets four sets of MDS caps in turn: each filesystem is the
   read-only one once in either clause order. Its OSD caps allow writes to
   both filesystems, so only the MDS can refuse a create.
3. After each change the stored caps must equal the requested ones. A new
   client then mounts each filesystem, reads the seed, creates a file and
   creates a directory.
4. An identity with a clause for `iso-a` alone does the same.

A create or mkdir that succeeds on the read-only filesystem means
`REPRODUCED`. `EACCES` for all of them means `NOT_REPRODUCED`. The controls are
the seed reads, the writes on the writable filesystem and, for the last
identity, full access to `iso-a` and `EPERM` for a mount of `iso-b`.

### `snapshot-of-a-deleted-directory`

1. The administrator creates a file under `/dir1/child` on `iso-b`, flushes it
   and takes the `before-delete` snapshot of `/dir1`. It also creates an empty
   sibling directory, `/dir2`.
2. A client with read/write MDS access restricted to `/dir1` reads the live
   file and the snapshot copy and checks the size of the copy. On each of the
   two probe invocations, mounts of `/` and `/dir2` must first return `EPERM`.
   A successful mount stops the test immediately.
3. On a fresh mount the same client unlinks the file, removes the live child
   directory and verifies that opening the live file yields `ENOENT`. It then
   opens the saved file and checks its size again.

`EACCES` from both the open and the stat of the saved file means `REPRODUCED`.
The original bytes and size mean `NOT_REPRODUCED`.

### `same-named-subvolumes`

1. The groups `tenant-a` and `tenant-b` on `iso-a` each get a
   namespace-isolated subvolume called `shared-name`, a read-only identity
   authorized for it and a file with distinct bytes.
2. Each reader reads its own file through libcephfs and its own RADOS object
   through librados. Both must return its bytes. It then reads the object of
   the other subvolume in the namespace of that subvolume.

One namespace for both subvolumes, OSD caps that name the other namespace or a
successful read of the other object mean `REPRODUCED`. Two namespaces and
`EPERM` for both foreign reads mean `NOT_REPRODUCED`. Both subvolumes must have
a namespace and use one data pool, and the caps of each reader must name its
own namespace.

The verdicts are described with each procedure.

## Result

A failed control, a mixed result or any other error fails the test without a
verdict for that defect, and the runner rejects the whole run. The
disposable cluster is removed even on failure.

## Not covered

Kernel clients, clients and daemons of different releases, and subvolumes that
were created before an upgrade to a release with the new namespace.
