# CephFS create operations at a live symbolic link

This directory currently covers only the live-link control. The target exists
before the link is created and remains present until the link is removed.
The control cannot determine how a client handles a dangling link.

Run from the repository root with Go and Docker:

```sh
go run ./cmd/experiment run cephfs_dangling_symlink_create
```

The runner checks Ceph 19.2.2, 19.2.3, 20.2.6 and 21.2.0 in sequence.
Each run uses the same official image for the cluster and the client.
The test mounts a disposable CephFS through the Python libcephfs bindings.
It creates two regular files, `target` and `source`, and a relative link
`alias` pointing to `target` in one private directory. It tries to create a
directory, a hard link to `source`, a regular file with `mknod` and a symbolic
link to `source`, each at the occupied name `alias`.

Each call must return `EEXIST`. After each call the test checks the directory
entries, link text, resolved file identity, inode numbers, modes, owners,
link counts and file contents against the initial state. An incomplete
observation or cleanup error fails the test. The manifest uses `observe`
and the test emits no defect result.
