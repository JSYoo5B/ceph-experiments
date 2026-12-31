# ARN operators in the condition of a bucket policy

## Defect

A statement of a bucket policy can have a condition. RGW accepts the operators
`ArnEquals`, `ArnNotEquals`, `ArnLike` and `ArnNotLike`, but in the affected
versions such a condition never matches (Ceph Tracker 70481). A `Deny` statement
with one of them has no effect.

`Condition::eval` in
[v19.2.2 rgw_iam_policy.cc](https://github.com/ceph/ceph/blob/v19.2.2/src/rgw/rgw_iam_policy.cc)
has the operators in a part that is not compiled, so they end in the default
case, which returns `false`.
[v19.2.3](https://github.com/ceph/ceph/blob/v19.2.3/src/rgw/rgw_iam_policy.cc)
compares the ARNs.

Quincy has no correction. Reef is corrected in 18.2.8 and Squid in 19.2.3, and
Tentacle has the correction from 20.2.0. [experiment.json](experiment.json) lists
the comparison set.

## Procedure

```sh
./experiment run rgw/iam_arn_condition_never_matches
```

One cluster with one OSD and one gateway. The gateway takes the keys for SSE-KMS from its
configuration, which is meant for tests, and has two keys whose IDs are ARNs. Each case has
a bucket of its own.

1. An upload with the second key must succeed without a policy.
2. The bucket gets a policy that denies `s3:PutObject` if the key ID is not equal to the
   first one. The operator is `StringNotEquals` in the control and `ArnNotEquals` in the
   case with the trigger.
3. An upload with the first key must succeed.
4. The test uploads an object with the second key. A HEAD then reads the key of the stored
   object. In the control the upload must be denied.

## Result

- `REPRODUCED`: the upload succeeded, and the object has the second key.
- `NOT_REPRODUCED`: the upload answered `403 AccessDenied`, and the HEAD answered
  `404`.
- Any other combination fails the run.

## Not covered

The other three operators and patterns in an ARN.
