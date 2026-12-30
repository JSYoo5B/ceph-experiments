# RGW UploadPartCopy from a name with a percent sign

## Defect

The `x-amz-copy-source` header names the source object with URL encoding, so a
percent sign in a name is `%25`. In the affected versions `UploadPartCopy` from
such an object aborts radosgw (Ceph Tracker 71458).

`RGWPutObj::init_processing` in
[v18.2.7 rgw_op.cc](https://github.com/ceph/ceph/blob/v18.2.7/src/rgw/rgw_op.cc)
decodes the header and then decodes the name of the object again. In
`anyname%.txt` the second pass finds an invalid escape sequence and returns an
empty name, and a later assertion requires that the name is not empty.
[v18.2.8](https://github.com/ceph/ceph/blob/v18.2.8/src/rgw/rgw_op.cc) decodes the
header once and refuses an empty name.

Quincy has no correction. Reef is corrected in 18.2.8, Squid in 19.2.3, and
Tentacle has the correction from 20.2.0. [experiment.json](experiment.json) lists
the comparison set.

## Procedure

```sh
./experiment run rgw/upload_part_copy_bad_source_abort
```

One cluster with one OSD, one gateway and one bucket with two objects of the same
bytes, `plain.txt` and `anyname%.txt`.

1. As the control, a multipart upload with one part copied from `plain.txt` must
   complete to an object with the bytes of the source.
2. The trigger is the same with the source `/<bucket>/anyname%25.txt`.
3. The test then reads the state and the log of the gateway container and gets
   `plain.txt` again.

## Result

- `REPRODUCED`: the request got no answer, the gateway ended, and its log has the
  failed assertion `!obj.empty()` of `RGWObjectCtx::set_atomic` followed by the abort.
- `NOT_REPRODUCED`: the completed object has the bytes of the source, and the
  gateway still serves `plain.txt`.
- A gateway that ended for another reason, a lost connection to a running one and
  any other answer fail the run.

## Not covered

A source that does not exist, a source with a version ID and `CopyObject`, which
reads the header elsewhere. The test does not restart the aborted gateway.
