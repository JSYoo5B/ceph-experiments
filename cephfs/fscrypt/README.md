# CephFS directory encryption through the kernel and ceph-fuse

## Behavior

This experiment observes the Linux fscrypt v2 API on two mounts of a
disposable CephFS. It distinguishes a client that declines directory ioctls
from one that accepts a policy and implements the key lifecycle.

## Procedure

```sh
go run ./cmd/experiment run cephfs/fscrypt
```

Use rootful Linux Docker without UID remapping. The engine kernel must
already list both `ceph` and `fuse` in `/proc/filesystems`. The client image
needs Python 3 and `/usr/bin/ceph-fuse`. Before starting the cluster, a
disposable container checks the UID mapping, filesystem registrations, effective `CAP_SYS_ADMIN`,
FUSE executable and access to `/dev/fuse`. A missing prerequisite fails the
run. The test never loads a kernel module or changes the host profile.

The preflight and mounting clients request `SYS_ADMIN` and
`apparmor=unconfined`. Only the preflight and FUSE clients receive
`/dev/fuse`. A client without these options must fail admission on each
path. The daemons and administrative client keep their default privileges.

### Required and logged answers

The reference platform is Linux 6.8.0 on x86-64 with the releases in
`experiment.json`. Four answers were established only there: the errno of the
first policy query, the policy for a key that was never added, the metadata
in the locked view and the snapshot name in the locked view. On the
reference platform the test requires them. With another kernel, architecture
or release it runs the same probes and logs these answers. The rest of the
key lifecycle, the encrypted contents and names, and the controls are
required everywhere.

### Client contract

Every Ceph container uses the selected image. The cluster issues AES CephX
keys for kernel compatibility. Clients use separate identities and mounts.
The kernel client gets MDS caps `allow rws`. The FUSE client gets `allow *`
because its policy update writes an fscrypt field through setattr
([v21.2.0 MDS](https://github.com/ceph/ceph/blob/v21.2.0/src/mds/Server.cc#L5643)).

The first query is `FS_IOC_GET_ENCRYPTION_POLICY_EX` on a new empty directory.
The kernel client must return `ENODATA` (no policy) everywhere. For ceph-fuse
the test checks the running binary's release against the image's Ceph CLI and
requires on the reference platform:

- **19.2.5 and 20.2.4** — `ENOTTY`. These clients do not request directory
  ioctls. The test unmounts after the query on this path.
- **21.2.0** — `ENODATA`, followed by all checks below. The probe uses the
  fixed buffer sizes expected by the
  [v21.2.0 FUSE handler](https://github.com/ceph/ceph/blob/v21.2.0/src/client/fuse_ll.cc#L964)
  for setting and reading the policy and adding a key.

Elsewhere `ENODATA` from ceph-fuse starts the checks below. `ENOTTY`,
`EOPNOTSUPP`, `EINVAL` or `ENOSYS` means that the client has no fscrypt
ioctls, and the test unmounts after logging it. Any other errno fails.

### Checks on a working client

1. Client A sets a policy naming an unregistered identifier in a separate
   directory as root. For the data directory it adds a fresh 64-byte key
   through standard input and sets AES-256-XTS contents, AES-256-CTS names
   and 32-byte padding. Both clients must read back the same v2 policy.
2. A reads two files, a symlink and a subdirectory. B sees the key as
   absent, four encoded names, `ENOENT` on plaintext lookups and `ENOKEY`
   opening the files. Adding an unrelated temporary key to B must leave
   this view locked. B reads the plaintext sibling control exactly.
3. Compare mode, mtime and file sizes by inode. On the reference platform
   the locked view must show the same mode, mtime and file sizes, and a
   size of 96 through the kernel and 39 through FUSE for the 39-byte
   symlink target. Flush the MDS journal and check four directory omap keys without
   plaintext names and an 8192-byte data object without either 32-byte
   plaintext end sample. Check the control object's exact bytes and
   plaintext dentry alongside them.
4. Removing the key with a file open must report busy files and incomplete
   removal. The open descriptor still reads the original bytes, while
   opening the other file fails with `ENOKEY`. After close and another
   removal attempt the key must be absent and the directory locked.
5. Remount A and require a locked view until the original key is added
   again with the same identifier. Create a snapshot and check the exact
   data through A and locked contents through B. On the reference platform
   the snapshot name must be encoded for B through the kernel and visible
   through FUSE.

The test removes the snapshot and keys, unmounts and waits for client
sessions to disappear. Cached inodes can keep key removal incomplete until
unmount. Failure cleanup attempts a lazy detach, checks the mount table
and stops the FUSE process. Container and cluster termination discard the
test directories and identities.

## Result

A pass requires both paths and all applicable controls. The test emits no
defect result. The object samples check storage behavior only.

## Not covered

This case does not cover mixed releases, other policies, shared key contexts
or other kernel versions and architectures.
