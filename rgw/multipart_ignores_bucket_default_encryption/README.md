# Multipart uploads and the default encryption of a bucket

## Defect

A bucket can have a default encryption for objects whose upload does not ask for
one. In the affected versions it is not applied to multipart uploads
(Ceph Tracker 59218). The object is stored as plain text although the bucket asks
for encryption.

In [v17.2.8 rgw_rest_s3.cc](https://github.com/ceph/ceph/blob/v17.2.8/src/rgw/rgw_rest_s3.cc)
the requests that store an object and the form uploads look at the default of the
bucket. `RGWInitMultipart_ObjStore_S3`, which decides on the encryption of all
parts, does not. In
[v18.2.0](https://github.com/ceph/ceph/blob/v18.2.0/src/rgw/rgw_rest_s3.cc) it does.

Quincy has no correction, and Reef has it from its first release. The affected
version is not older than 17.2.4, because single uploads ignored the default
before. [experiment.json](experiment.json) lists the comparison set.

## Procedure

```sh
./experiment run rgw/multipart_ignores_bucket_default_encryption
```

One cluster with one OSD and one gateway. The cases share it, because each has a bucket
of its own. The gateway takes the key for SSE-KMS from its configuration, which is
meant for tests. For each object the test reads what the gateway reports and searches
the data pool for its text.

1. The test stores an object and then sets `aws:kms` as the default encryption of the
   bucket. As a control, the object must be found as plain text.
2. As a control, another object of a single upload to the same bucket must be encrypted.
3. The trigger is a multipart upload without encryption headers. In the other case it is
   one more single upload, which must be encrypted.

## Result

- `REPRODUCED`: the gateway reports no encryption, and the text is in the pool.
- `NOT_REPRODUCED`: the gateway reports `aws:kms` with the key, and the text is not
  in the pool.
- A report that contradicts the pool fails the run.

## Not covered

`AES256` as the default encryption.
