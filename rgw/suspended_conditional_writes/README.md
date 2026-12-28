# Conditional writes after suspending bucket versioning

## Defect

In Tentacle 20.2.4 a suspended write names no instance. The write path
looks up the current version only for a nonempty instance, so it can check
the object logical head (OLH) itself. Tentacle 20.2.5 and Umbrella 21.2.0
also follow the OLH for such writes and use an empty state when no current
version exists. See Ceph Tracker 80325 and `RGWRados::Object::Write::_do_write_meta`
in `src/rgw/driver/rados/rgw_rados.cc`.

In `src/rgw/rgw_rest_s3.cc` at v19.2.5 and v20.2.0, multipart completion
does not read the conditional headers. The RADOS write path also compares
a quoted If-Match directly to the stored ETag. At v20.2.1 multipart
preconditions and the instance-only lookup coexist. The experiment needs
a working never-versioned control for both writers.

## Procedure

Run `go run ./cmd/experiment run rgw/suspended_conditional_writes` on a
Linux Docker host from the repository root. TestRGWSuspendedConditionalWrites
uses one OSD and one gateway. It covers PUT and single-part uploads with
the precondition on CompleteMultipartUpload.

Each writer first runs on a never-versioned bucket. The second bucket
has a distinct key for each writer, written with versioning enabled and
listed after suspension. Fresh keys in both buckets must accept a single
conditional create and refuse a duplicate.

1. On the existing key, If-None-Match `*` must fail with 412. If-Match
   with the current quoted ETag must succeed and a wrong ETag must fail
   with 412.
2. Delete the key and check absence. Suspension must produce a null
   delete marker. If-Match with the previous ETag now expects 404
   NoSuchKey. If-None-Match `*` should recreate the key.
3. When recreation succeeds, repeat the duplicate refusal and replace
   with the new ETag. Otherwise there is no current ETag for this pair.

## Result

A 412 PreconditionFailed in place of a success or the expected 404 on
the suspended sequence gives REPRODUCED. All expected responses give
NOT_REPRODUCED. Other errors and control failures invalidate the run.
Fresh GETs verify written bytes and unchanged state after refusals.
The original version must survive below the latest null version or marker.
Rejected uploads are aborted and the upload list must be empty.

## Not covered

Concurrent writers and multi-part data layouts are outside this case.
