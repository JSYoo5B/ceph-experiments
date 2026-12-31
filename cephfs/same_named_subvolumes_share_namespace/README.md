# Isolated subvolumes with one name in two groups share a RADOS namespace

## Defect

A namespace-isolated subvolume keeps its file data in its own RADOS namespace,
and the OSD caps of its clients name that namespace (Ceph Tracker 70668). In
[19.2.3](https://github.com/ceph/ceph/blob/v19.2.3/src/pybind/mgr/volumes/fs/operations/versions/subvolume_base.py)
the namespace contains the subvolume name but not its group. Two subvolumes
with one name in different groups share it, and a client of one can read the
objects of the other through librados.
[19.2.4](https://github.com/ceph/ceph/blob/v19.2.4/src/pybind/mgr/volumes/fs/operations/versions/subvolume_base.py)
adds the group to the namespace. Tentacle 20.2.4 has the correction too.

[Nautilus 14.2.4](https://github.com/ceph/ceph/blob/v14.2.4/src/pybind/mgr/volumes/fs/subvolspec.py)
already derives the namespace from the subvolume name alone. This statement
comes from the source. The experiment does not run that release.

## Procedure

Run `./experiment run cephfs/same_named_subvolumes_share_namespace` on a Linux
Docker host. The cluster and all clients use the same Ceph image, including its
Python libcephfs. No host mount is needed.

1. The groups `group-a` and `group-b` each get a namespace-isolated subvolume
   called `shared-name`, a file with content of its own and a client that Ceph
   authorizes to read the subvolume. The clients have no administrator key.
2. Both subvolumes must have a namespace and use one data pool. Each client must
   read its own file through libcephfs and the RADOS object of that file with
   the `rados` command.
3. Each client reads the object of the other subvolume in the namespace of that
   subvolume.

## Result

One namespace for both subvolumes and the content of the other file for both
clients mean `REPRODUCED`. Two namespaces and `EPERM` for both reads mean
`NOT_REPRODUCED`. Anything else fails the test.

## Not covered

Subvolumes that were created before an upgrade to a release with the new
namespace.
