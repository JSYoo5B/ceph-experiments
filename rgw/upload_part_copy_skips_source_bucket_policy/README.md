# Policy of the source bucket in UploadPartCopy

## Defect

The policy of a bucket can deny a user to read its objects, also if the ACL of an
object allows it. In the affected versions `UploadPartCopy` does not look at the
policy of the source bucket (Ceph Tracker 67590). The user can copy the object as
a part of an upload to another bucket and read it there.

`RGWPutObj::verify_permission` in
[v19.2.0 rgw_op.cc](https://github.com/ceph/ceph/blob/v19.2.0/src/rgw/rgw_op.cc)
reads the policy from the attributes of the source bucket, but nothing has loaded
them. [v19.2.1](https://github.com/ceph/ceph/blob/v19.2.1/src/rgw/rgw_op.cc) loads
them before.

Quincy has no correction. Reef is corrected in 18.2.5 and Squid in 19.2.1.
[experiment.json](experiment.json) lists the comparison set.

## Procedure

```sh
./experiment run rgw/upload_part_copy_skips_source_bucket_policy
```

One cluster with one OSD, one gateway and two users with a bucket each. The first
user stores an object of 6 MiB with an ACL that lets the second one read it.

1. As a control, the second user must be able to copy the object as a part.
2. The first user sets a policy that denies `s3:GetObject` to the second one. As
   controls, a GET and `CopyObject` by the second user must be refused.
3. The trigger is another part copy by the second user. If it succeeds, the test
   completes the upload and compares the new object with the source.

## Result

- `REPRODUCED`: the new object has the bytes of the source.
- `NOT_REPRODUCED`: the part copy answered `403 AccessDenied`.
- Any other answer fails the run.

## Not covered

A copy of a range, and a policy that allows what the ACL does not.
