# StringNotEquals with several values in a bucket policy

## Defect

A bucket policy can allow a request on the condition that a value is not in a list.
In the affected versions such a condition also matches a value in the list, if the
list has more than one (Ceph Tracker 73146). An Allow statement then grants what it
should exclude.

`Condition::eval` in
[v20.2.2 rgw_iam_policy.cc](https://github.com/ceph/ceph/blob/v20.2.2/src/rgw/rgw_iam_policy.cc)
is true for `StringNotEquals` if the value differs from any one of the list.
[v20.2.3](https://github.com/ceph/ceph/blob/v20.2.3/src/rgw/rgw_iam_policy.cc)
requires that it differs from all of them.

Quincy and Reef have no correction. Squid is corrected in 19.2.9 and Tentacle in
20.2.3. [experiment.json](experiment.json) lists the comparison set.

## Procedure

```sh
./experiment run rgw/policy_string_not_equals_multiple_values
```

One cluster with one OSD and one gateway. The policies of two buckets each allow a
user to list the bucket unless the prefix is excluded. One excludes `secret` and the
other one `secret` and `private`.

1. As controls, a user lists the bucket that excludes one prefix. The gateway must
   deny the prefix `secret` and allow `public`.
2. The trigger is the same with the other bucket.

## Result

- `REPRODUCED`: the gateway allows both prefixes of the second bucket.
- `NOT_REPRODUCED`: it denies `secret` with `AccessDenied` and allows `public`.
- Any other answer fails the run.

## Not covered

The other negated conditions, for example `StringNotLike`, and a Deny statement with
such a condition.
