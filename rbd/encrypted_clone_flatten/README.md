# Flattening and restoring a LUKS2 RBD clone

## Behavior

A LUKS2 clone that was formatted with its own passphrase also needs the
passphrase of its parent, because it reads inherited data. The experiment
observes which passphrase opens the clone once it is flattened, and once it
is restored from a backup under a new name.

## Procedure

Run from the repository root with Go and a Linux Docker engine:

```sh
go run ./cmd/experiment run rbd/encrypted_clone_flatten
```

Each run uses one Ceph image for a single-OSD cluster, an administrative
backup client and a client restricted to the consumer namespace of a
replicated pool. The image must provide Python 3 with rados and rbd bindings,
including LUKS2 formatting on clones and encryption_load2. No kernel mapping
is needed.

### Steps

1. Write 2 MiB to a 64 MiB LUKS2 parent and protect a snapshot. An
   unformatted clone opens with the parent passphrase. Overwrite a prefix
   and check both the patch and the untouched suffix.
2. Format a second clone with its own passphrase. Loading just that
   passphrase must fail. Load the child and parent passphrases in that order
   with `encryption_load2`, read the original bytes and patch the prefix.
   The Python client keeps both passphrases as byte strings throughout the call.
3. Flatten with both layers loaded so librbd can read inherited data and
   write it under the child's encryption. Check that the parent link is
   gone, the parent passphrase fails and the child passphrase opens the
   exact patched bytes. Verify the original parent data, delete the snapshot
   and parent, then reopen the same child by name and check its ID and data.
4. Export the child with `rbd.ExportBackup` and restore it under a new name
   with `rbd.RestoreBackup`. Check the raw size, LUKS signature and absence
   of a parent. Repeat the passphrase and data checks. At the offset given
   by raw size minus decrypted size, the first 4 KiB of raw data must
   differ from the plaintext.

Every expected refusal must be a librbd `PermissionError` with `EPERM`.
Each client session checks the cluster FSID and pool ID. The test checks
the remaining images and trash after each phase and restores and reads
sentinels in the default and foreign namespaces. It removes the test images
and tears down the disposable cluster and clients even if a phase fails.

## Result

This is an observation without a known defect. A pass requires all steps
and controls. Any missing prerequisite, unsupported operation or failed
check fails the run. Quincy (17.2.0 through 17.2.8) is excluded because the
experiment formats a clone separately. There `Image<I>::encryption_format` in
`v17.2.8 src/librbd/api/Image.cc` refuses every image that has a parent, so
the child's LUKS2 format fails with `EOPNOTSUPP`.

## Not covered

The experiment does not exercise LUKS1, raw flatten, journaling or chains
deeper than a parent and child.
