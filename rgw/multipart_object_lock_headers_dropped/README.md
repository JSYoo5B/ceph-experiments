# RGW object lock headers of a multipart upload

## Defect

A client can lock an object with headers of the request that creates its
multipart upload. The affected versions ignore these headers without an error
(Ceph Tracker 63724). The completed object is not locked, and a user can delete
the version that was meant to be kept.

In [v18.2.8 rgw_rest_s3.cc](https://github.com/ceph/ceph/blob/v18.2.8/src/rgw/rgw_rest_s3.cc)
only `PutObject` and `CopyObject` read the object lock headers. From
[v19.2.0](https://github.com/ceph/ceph/blob/v19.2.0/src/rgw/rgw_rest_s3.cc) the
creation of an upload reads them too, and `RGWInitMultipart::execute` in
`src/rgw/rgw_op.cc` stores them with the upload.

Quincy and Reef have no correction. Squid, Tentacle and Umbrella have it from
their first releases. [experiment.json](experiment.json) lists the comparison
set.

## Procedure

```sh
./experiment run rgw/multipart_object_lock_headers_dropped
```

One cluster with one OSD, one gateway and one bucket with object lock and without
a default retention. For each object the test reads the legal hold of its
version, deletes the version by its ID and looks for it.

1. As controls, a legal hold from a plain PUT and one that is set on a completed
   multipart upload must be `ON`, and the deletion must fail with
   `403 AccessDenied`.
2. The trigger is a multipart upload that is created with
   `x-amz-object-lock-legal-hold: ON`.

## Result

- `REPRODUCED`: the version has no legal hold, and the deletion removed it.
- `NOT_REPRODUCED`: the legal hold is `ON`, the deletion failed with
  `403 AccessDenied`, and the version is still there.
- A missing hold with a refused deletion, a hold with a successful one and any
  other combination fail the run.

## Not covered

The headers for a retention mode and date, which go the same way, and default
retention rules of the bucket.
