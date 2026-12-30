# Inline policy of an RGW user after a change of the user

## Defect

`PutUserPolicy` stores an inline policy in the attributes of a user. In the
affected versions any later change of the user with `radosgw-admin`, such as
another display name, removes the policy. If it denied something, the user can do
it again (Ceph Tracker 63134).

`RGWUser::init` in
[v18.2.4 rgw_user.cc](https://github.com/ceph/ceph/blob/v18.2.4/src/rgw/driver/rados/rgw_user.cc)
takes the information of the user that it found, but not the attributes. The
operation then stores the user without them.
[v18.2.5](https://github.com/ceph/ceph/blob/v18.2.5/src/rgw/driver/rados/rgw_user.cc)
takes them over.

Quincy has no correction. Reef is corrected in 18.2.5, and Squid has the
correction from its first release. [experiment.json](experiment.json) lists the
comparison set.

## Procedure

```sh
./experiment run rgw/user_modify_drops_user_policy
```

One cluster with one OSD, one gateway and two users. One has the `user-policy`
capability and manages the policy of the other.

1. As controls, the other user must be able to create a bucket. After it gets an
   inline policy that denies `s3:CreateBucket`, the policy must be listed and a
   new bucket must be refused.
2. The trigger is `radosgw-admin user modify` with another display name.
3. The test lists the policies of the user, and the user tries to create a bucket.

## Result

- `REPRODUCED`: the user has no policy and created the bucket.
- `NOT_REPRODUCED`: the policy is listed, and the bucket was refused with
  `403 AccessDenied`.
- A list that contradicts the answer to the user and any other error fail the run.

## Not covered

Other operations that store the user, such as `subuser create`, and the admin API
of the gateway.
