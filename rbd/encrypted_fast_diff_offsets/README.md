# Offsets of a fast diff of an encrypted image

## Defect

`diff_iterate` reports which parts of an image have data. With `whole_object` it reads
the object map of the image and reports whole objects. If the encryption of the image
is loaded, the affected versions report wrong offsets (Ceph Tracker 66570). A tool
that copies only the reported parts misses data.

An encrypted image begins with a header, and the client does not see this area. The
objects are those of the whole image. `DiffIterate<I>::execute` in
[v17.2.7 DiffIterate.cc](https://github.com/ceph/ceph/blob/v17.2.7/src/librbd/api/DiffIterate.cc)
uses the offset of the client as the one in the whole image.
[v17.2.8](https://github.com/ceph/ceph/blob/v17.2.8/src/librbd/api/DiffIterate.cc)
adds the header.

Quincy is corrected in 17.2.8 and Reef in 18.2.5, and Squid has the correction from
its first release.
[experiment.json](experiment.json) lists the comparison set.

## Procedure

```sh
./experiment run rbd/encrypted_fast_diff_offsets
```

One cluster with one OSD and a pool. The plain and the encrypted case each have an image
of 64 MiB with 4 MiB objects and the feature `fast-diff`. The encrypted one gets the
format LUKS1. A program with the Python binding of librbd opens the image, loads its
encryption and writes 4 KiB at the offsets 0 and 20 MiB. The diffs follow in the same
program.

1. As controls, `diff_iterate` with `whole_object` must report the objects at both
   offsets of the plain image, and without `whole_object` the written parts of both
   images. Both images must have the feature and a valid object map after the diffs.
2. The trigger is `diff_iterate` with `whole_object` for the encrypted image.

## Result

- `REPRODUCED`: it reports the objects at 0, 4 and 24 MiB. The first one has the header.
  The others are behind the data at 0 and 20 MiB by the size of the header, 4 MiB.
- `NOT_REPRODUCED`: it reports exactly the objects at 0 and 20 MiB.
- Any other extents fail the run.

## Not covered

The format LUKS2, a diff between snapshots, and cloned images.
