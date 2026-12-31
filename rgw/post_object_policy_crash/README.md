# RGW form upload to a bucket with a policy

## Defect

S3 also takes an upload as a signed HTML form (`POST` object). In the affected
versions such an upload crashes radosgw if the bucket has any policy, even one
that does not concern uploads (Ceph Tracker 57911).

`RGWPostObj_ObjStore_S3::get_params` in
[v17.2.5 rgw_rest_s3.cc](https://github.com/ceph/ceph/blob/v17.2.5/src/rgw/rgw_rest_s3.cc)
creates the object of the form without its bucket. `RGWPostObj::execute` in
`src/rgw/rgw_op.cc` evaluates the policy for the name of the object, which needs
the bucket. [v17.2.6](https://github.com/ceph/ceph/blob/v17.2.6/src/rgw/rgw_rest_s3.cc)
creates the object from the bucket.

Quincy is corrected in 17.2.6, and Reef has the correction from its first
release. [experiment.json](experiment.json) lists the comparison set.

## Procedure

```sh
./experiment run rgw/post_object_policy_crash
```

Each case starts one cluster with one OSD, one gateway and one bucket, because the
trigger ends the gateway.

1. As the control, a signed form upload must store its object while the bucket has no
   policy.
2. The trigger is the same form for a bucket with a policy that lets everybody read its
   objects.

Before the form a PUT of the owner must succeed, also with the policy. After it the
test reads the state and the log of the gateway container and gets the object.

## Result

- `REPRODUCED`: the upload got no answer, the gateway ended, and its log reports a
  segmentation fault.
- `NOT_REPRODUCED`: the upload answered 204, and the object has the bytes of the
  form.
- A gateway that ended for another reason, a lost connection to a running one, a
  refused upload and a missing object fail the run.

## Not covered

A user with an IAM policy, for which the gateway evaluates the same name. The test
does not restart the crashed gateway.
