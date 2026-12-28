# libcephfs creates through a dangling symlink at the new name

## Defect

`mkdir`, `symlink`, `link` and `mknod` must report `EEXIST` when the new name
is a symlink, whether or not its target exists. A caller that treats `EEXIST`
as "someone else has this name" relies on it. In affected clients the
operation succeeds at a dangling symlink and makes its entry at the symlink's
target, a path the caller never named (Ceph Tracker 82376).

### Mechanism

The path walk in
[v19.2.3 Client.cc](https://github.com/ceph/ceph/blob/v19.2.3/src/client/Client.cc)
resolves the whole new name and follows a symlink in the last component by
default. `_symlink` and `_mknod` only ask it to accept a missing last
component, as does `mkdirat`, and `_link` treats `ENOENT` from the walk as a
free name. With a dangling symlink the walk ends at the missing target, whose
directory becomes the parent of the new entry. With a live symlink it ends at
an existing file and the operation reports `EEXIST`, so only a dangling
symlink shows the defect.

[v19.2.2](https://github.com/ceph/ceph/blob/v19.2.2/src/client/Client.cc)
resolves the directory first and looks the last component up without following
it. Later Squid, Tentacle and Umbrella releases keep the form of 19.2.3. See
[experiment.json](experiment.json) for the comparison set.

## Procedure

```sh
go run ./cmd/experiment run cephfs/dangling_symlink_create
```

Each image supplies the cluster, its filesystem and the client. The client
uses the Python libcephfs bindings as `client.admin`. The kernel client and
`ceph-fuse` are not used, because the kernel resolves the last component
before it asks the filesystem.

### Trigger and controls

There are eight cases: each operation with a relative and with an absolute
symlink target. Each has its own directory with `link`, a symlink to the
missing `there/absent`, an empty directory `there`, regular files and `live`,
a symlink to an existing file.

One mount prepares the cases. A second mount checks that each `link` dangles
and runs the operation at four names, keeping each errno. A third mount, made
after the second is gone, reads what the names are.

1. At an unused name the operation succeeds and makes its entry.
2. At a regular file it reports `EEXIST` and the file stays.
3. At `live` it reports `EEXIST` and the symlink and its file stay.
4. The trigger is the operation at `link`.

A final mount removes every case, also after a failure.

## Result

- `REPRODUCED`: at least one operation succeeded at the dangling symlink, the
  symlink is unchanged and its target now holds what the operation makes. A
  hard link must have the inode of its source and a symlink the given text.
  The symptoms name each such case.
- `NOT_REPRODUCED`: every operation reported `EEXIST` and made nothing.
- `condition not established`, `control failed` or `another fault` fail the
  run. The last one covers any other outcome at the dangling symlink, such as
  another errno or a replaced symlink.

## Not covered

`open` with `O_CREAT`, `rename` onto a dangling symlink, device nodes and
FIFOs, chains of symlinks, a target whose directory does not exist and a
client without permission to create in the target's directory.
