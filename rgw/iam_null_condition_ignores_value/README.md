# The value of a Null condition in a bucket policy

## Defect

The condition `Null` of a policy checks whether a request has a key: `"true"` matches
if the key is absent and `"false"` if it is present. The affected versions treat both
as `"true"` (Ceph Tracker 74736). A statement with `"false"` applies to the opposite
requests, so a Deny can be bypassed.

`Condition::eval` in
[v20.2.2 rgw_iam_policy.cc](https://github.com/ceph/ceph/blob/v20.2.2/src/rgw/rgw_iam_policy.cc)
only looks for the key.
[v20.2.3](https://github.com/ceph/ceph/blob/v20.2.3/src/rgw/rgw_iam_policy.cc)
compares the result with the value.

Quincy and Reef have no correction. Squid is corrected in 19.2.9 and Tentacle in
20.2.3. [experiment.json](experiment.json) lists the comparison set.

## Procedure

```sh
./experiment run rgw/iam_null_condition_ignores_value
```

One cluster with one OSD and one gateway. The cases share it, because each has a bucket
and a user of its own. The policy of the bucket allows the user to upload objects and
denies it again with the condition `Null` for the key `s3:x-amz-grant-read`. The key is
present if the request has the header `x-amz-grant-read`.

1. As the control, the user uploads to the bucket with `"true"`. The gateway must
   allow the upload with the header and deny the one without it.
2. The trigger is the same with the other bucket.

The key for the algorithm of SSE-C would be a more common case. Quincy, Reef and Squid,
also 19.2.9, never set this key for a policy (`rgw_iam_add_crypt_attrs` in
[v19.2.9 rgw_op.cc](https://github.com/ceph/ceph/blob/v19.2.9/src/rgw/rgw_op.cc)),
so it cannot show the correction there. All versions set the key of this experiment.

## Result

- `REPRODUCED`: the bucket with `"false"` gives the same answers as the one with `"true"`.
- `NOT_REPRODUCED`: it denies the upload with the header with `AccessDenied` and
  allows the one without it.
- Any other answer fails the run.

## Not covered

The keys for server-side encryption, and policies of users and roles.
