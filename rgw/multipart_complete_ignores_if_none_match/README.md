# If-None-Match for the completion of a multipart upload

## Defect

With the header `If-None-Match: *` a client can store an object only if its key does
not exist. The affected versions honor this for an upload in a single request, but
ignore it for `CompleteMultipartUpload` (Ceph Tracker 73076). The upload replaces the
existing object without an error.

`RGWCompleteMultipart::execute` in
[v20.2.1 rgw_op.cc](https://github.com/ceph/ceph/blob/v20.2.1/src/rgw/rgw_op.cc)
passes the condition to the completion.
[v20.2.0](https://github.com/ceph/ceph/blob/v20.2.0/src/rgw/rgw_op.cc) does not.

Quincy, Reef and Squid have no correction. Tentacle is corrected in 20.2.1. [experiment.json](experiment.json) lists the comparison set.

## Procedure

```sh
./experiment run rgw/multipart_complete_ignores_if_none_match
```

One cluster with one OSD and one gateway. The uploads go to a bucket without versioning
and have a key each. They use one cluster, because none changes it for the others. The
test reads the object after each upload.

1. As controls, an upload in a single request with the header to the existing key must
   fail with `PreconditionFailed`, and a multipart upload with the header at its
   completion must store an object with a new key.
2. The trigger is a multipart upload to the existing key that is completed with the
   header.

## Result

- `REPRODUCED`: the completion succeeds, and the object has the new data.
- `NOT_REPRODUCED`: it fails with `PreconditionFailed`, and the object has the old
  data.
- Any other combination fails the run.

## Not covered

The header `If-Match`, buckets with versioning, and two uploads at the same time.
