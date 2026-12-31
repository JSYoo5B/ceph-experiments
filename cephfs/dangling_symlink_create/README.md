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
./experiment run cephfs/dangling_symlink_create
```

Each image supplies the cluster, its filesystem and the client. The client
uses the Python libcephfs bindings as `client.admin`. The kernel client and
`ceph-fuse` are not used, because the kernel resolves the last component
before it asks the filesystem.

### Trigger and controls

Each case puts something else at the new name and runs all four operations. An
operation has its own directory with the new name, an empty directory `there`
and regular files. The symlinks are relative in one case and absolute in
another.

1. With nothing at the name, the operation succeeds and makes its entry.
2. At a regular file it reports `EEXIST` and the file stays.
3. At a symlink to an existing file it reports `EEXIST`, and the symlink and its
   file stay.
4. The trigger is the operation at a symlink to the missing `there/absent`.

One mount prepares the directories. A second mount looks at the name and at
`there/absent` and runs the operation. A third mount reads what the names are.
The cases share the cluster, because each has its own directories.

## Result

- `REPRODUCED`: at the relative and at the absolute dangling symlink, at least one
  operation succeeded, the symlink is unchanged and its target now holds what the
  operation makes. A hard link must have the inode of its source and a symlink the
  given text. The log names these operations. All others reported `EEXIST`.
- `NOT_REPRODUCED`: every operation at both reported `EEXIST` and made nothing.
- Any other outcome at the dangling symlink, such as another errno or a
  replaced symlink, fails the run. So do different results of the two symlinks and
  a control or a condition that does not hold.

## Not covered

`open` with `O_CREAT`, `rename` onto a dangling symlink, device nodes and
FIFOs, chains of symlinks, a target whose directory does not exist and a
client without permission to create in the target's directory.
