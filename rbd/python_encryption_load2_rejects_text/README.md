# Text passphrases in encryption_load2

## Defect

`encryption_load2` of the Python binding opens an encrypted clone whose ancestors have
other passphrases. It gets one passphrase for each image. If they are text, the binding
converts each one to bytes. The affected versions keep only a pointer to the bytes and
release them when they convert the next passphrase (Ceph Tracker 80552). Something else
can then use this memory, so that librbd reads a wrong passphrase and refuses to open the
clone.

`encryption_load2` in
[v20.2.6 rbd.pyx](https://github.com/ceph/ceph/blob/v20.2.6/src/pybind/rbd/rbd.pyx) holds only the last converted passphrase.
[v21.2.1](https://github.com/ceph/ceph/blob/v21.2.1/src/pybind/rbd/rbd.pyx) holds all of them until the end of the call.

Squid is corrected in 19.2.9 and Umbrella in 21.2.1. Reef 18.2.8 and Tentacle 20.2.6 have
no correction. Quincy does not have the function.
[experiment.json](experiment.json) lists the comparison set.

## Procedure

```sh
./experiment run rbd/python_encryption_load2_rejects_text
```

One cluster with one OSD and a pool. The pool has an encrypted image, a clone of it, and a
clone of this clone. Each has a passphrase of its own.

1. As controls, `encryption_load` must open the first image with its passphrase as text,
   and `encryption_load2` too. `encryption_load2` must open the last clone with three
   passphrases as bytes. Both functions must refuse a wrong passphrase.
2. The trigger is `encryption_load2` on the last clone with the same three passphrases as
   text.

The affected versions do not lose the last passphrase of a call. A single one as text
therefore works. The test also opens the clone in the middle with two passphrases as text,
but only logs the result.

## Result

- `REPRODUCED`: `encryption_load2` refuses the three passphrases as text.
- `NOT_REPRODUCED`: it opens the clone, which has the data of the first image.
- Any other combination fails the run.

## Not covered

LUKS1, and passphrases with other lengths.
