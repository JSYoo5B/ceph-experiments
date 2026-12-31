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

Run `./experiment run rgw/suspended_conditional_writes` on a
Linux Docker host from the repository root. One cluster with one OSD and one
gateway. The cases send the condition with PUT or with the
CompleteMultipartUpload of an upload with one part. They share the cluster,
because each has a bucket of its own.

As the control, two cases use a bucket that never had versioning. In the other
two the key is written with versioning enabled, which is then suspended. The
version from before must be the only one. In every bucket a new key must accept
a single conditional create and refuse a duplicate.

1. On the existing key, If-None-Match `*` must fail with 412. If-Match
   with the current quoted ETag must succeed and a wrong ETag must fail
   with 412.
2. The key is deleted and must be absent. Suspension must produce a null
   delete marker. If-Match with the previous ETag now expects 404
   NoSuchKey. If-None-Match `*` should recreate the key.
3. When recreation succeeds, the test repeats the duplicate refusal and
   replaces with the new ETag. Otherwise there is no current ETag.

## Result

A 412 PreconditionFailed in place of a success or the expected 404 with
suspended versioning gives REPRODUCED, if no write has another wrong answer.
All expected responses give NOT_REPRODUCED. PUT and CompleteMultipartUpload must
give the same result. Other errors and control failures
invalidate the run. Fresh GETs verify written bytes and unchanged state after
refusals. The original version must survive below the latest null version or
marker. Rejected uploads are aborted and the upload list must be empty.

## Not covered

Concurrent writers and multi-part data layouts are outside this case.
