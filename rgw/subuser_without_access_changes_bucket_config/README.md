# Bucket settings and the access of a subuser

## Defect

A subuser of RGW has an access level that limits what it may do with the buckets
of its user. In the affected versions a subuser with read access or none can still
change settings of a bucket (Ceph Tracker 69104). It can suspend the versioning,
for example, or replace the CORS rules and the default retention.

`RGWSetBucketVersioning`, `RGWPutCORS` and `RGWPutBucketObjectLock` in
[v18.2.8 rgw_op.cc](https://github.com/ceph/ceph/blob/v18.2.8/src/rgw/rgw_op.cc)
only check that the request comes from the owner of the bucket, which a subuser
is, or that a policy allows it.
[v19.2.0](https://github.com/ceph/ceph/blob/v19.2.0/src/rgw/rgw_op.cc) uses the
general check of a bucket, which applies the access level.

Quincy and Reef have no correction. Squid has it from its first release.
[experiment.json](experiment.json) lists the comparison set.

## Procedure

```sh
./experiment run rgw/subuser_without_access_changes_bucket_config
```

One cluster with one OSD, one gateway and one user. The user has a subuser with read
access and one without an access level. The user and each subuser have a case with two
buckets of the user, one with object lock. The cases use one cluster, because none
changes it for the others.

1. As a condition, the first subuser must be able to read an object, and both must be
   refused to store one.
2. The user sets the versioning, a CORS rule and a default retention.
3. The trigger is a change of all three by a subuser. The user then reads the
   settings. As the control, the same change by the user must be accepted.

## Result

- `REPRODUCED`: both subusers changed all three settings.
- `NOT_REPRODUCED`: all changes of both answered `403 AccessDenied`, and the settings
  are as the user set them.
- Any other combination fails the run, and so do different results of the subusers.

## Not covered

Other operations on the settings of a bucket.
