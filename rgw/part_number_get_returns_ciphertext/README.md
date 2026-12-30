# A read by part number of an encrypted object

## Defect

`GetObject` with `partNumber` returns one part of an object that was stored with a
multipart upload. If the object is encrypted, the affected versions return the stored
bytes without decryption and report success (Ceph Tracker 68292).

For such a read `get_part_obj_state` in
[v19.2.0 rgw_rados.cc](https://github.com/ceph/ceph/blob/v19.2.0/src/rgw/driver/rados/rgw_rados.cc)
switches to the RADOS object of the part, which does not have the attributes of the
encryption.
[v19.2.1](https://github.com/ceph/ceph/blob/v19.2.1/src/rgw/driver/rados/rgw_rados.cc)
copies them from the object.

Reef has the defect from 18.2.8, the first release of its series with this parameter,
and no correction. Squid is corrected in 19.2.1, and Tentacle has the correction from
its first release.
[experiment.json](experiment.json) lists the comparison set.

## Procedure

```sh
./experiment run rgw/part_number_get_returns_ciphertext
```

One cluster with one OSD and one gateway, which accepts customer keys without TLS. The
test uploads the same two parts of 5 MiB and 1 KiB as an object without encryption and
as one with SSE-C.

1. As controls, a read of the whole encrypted object must return the data, and a read
   of part 1 of the other object must return the part. A release without the parameter
   ignores it and returns the whole object.
2. The trigger is a read of part 1 of the encrypted object with its key.

## Result

- `REPRODUCED`: the answer has the status of a success and the length of the part, but
  other bytes.
- `NOT_REPRODUCED`: it has the same data as the one for the object without encryption.
- Any other answer fails the run.

## Not covered

Other kinds of server-side encryption, compression, and the parts after the first.
