# Flattening and restoring a LUKS2 RBD clone

## Behavior

A LUKS2 clone that was formatted with its own passphrase also needs the
passphrase of its parent, because it reads inherited data. The experiment
observes which passphrase opens the clone once it is flattened, and once it
is restored from a backup under a new name.

## Procedure

Run from the repository root with Go and a Linux Docker engine:

```sh
./experiment run rbd/encrypted_clone_flatten
```

Each run uses one Ceph image for a single-OSD cluster and its client. The image
must provide Python 3 with the rados and rbd bindings, including LUKS2
formatting of clones and `encryption_load2`. No kernel mapping is needed.

### Steps

1. Write 2 MiB to a 64 MiB LUKS2 parent and protect a snapshot. As the control,
   an unformatted clone opens with the parent passphrase. Overwrite a prefix and
   check both the patch and the untouched suffix.
2. Format a second clone with its own passphrase. Loading just that passphrase
   must fail. With the child and parent passphrases, loaded in that order with
   `encryption_load2`, the clone must return the original bytes. Then patch the
   prefix.
3. Flatten with both layers loaded so librbd can read inherited data and write
   it under the child's encryption. Check the original parent data, and delete
   the snapshot and the parent.
4. Export the child with `rbd.ExportBackup` and restore it under a new name with
   `rbd.RestoreBackup`.
5. The flattened and the restored image must have no parent. The child passphrase
   must open the exact patched bytes, and the parent passphrase must fail. Without
   the encryption, the images must have the raw size and the LUKS signature. At the
   offset given by raw size minus decrypted size, the first 4 KiB of raw data must
   differ from the plaintext.

Every expected refusal must be a librbd `PermissionError` with `EPERM`.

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
