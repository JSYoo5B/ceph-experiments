# Restore from the cloud for zero days

## Defect

A lifecycle rule can move objects to another S3 service, and `RestoreObject` brings them
back for a number of days. Zero days are not valid. The affected versions accept such a
request and mark the object as being restored, but never restore it (Ceph Tracker 75354).
The mark stays, so that all later requests to restore the object are refused.

`RadosObject::restore_obj_from_cloud` in
[v20.2.6 rgw_sal_rados.cc](https://github.com/ceph/ceph/blob/v20.2.6/src/rgw/driver/rados/rgw_sal_rados.cc)
returns without an error for zero days. `RGWRestoreObj_ObjStore_S3::get_params` in
[v21.2.0 rgw_rest_s3.cc](https://github.com/ceph/ceph/blob/v21.2.0/src/rgw/rgw_rest_s3.cc)
refuses the request.

Tentacle has no correction. Umbrella has it from 21.2.0.
[experiment.json](experiment.json) lists the comparison set.

## Procedure

```sh
./experiment run rgw/cloud_restore_days_zero_stuck
```

One cluster with one OSD and one gateway. The storage class `CLOUD` has the tier type
`cloud-s3` and keeps the head of a moved object. Its endpoint is the same gateway, with
another bucket. A lifecycle rule moves two objects there, and the test then deletes the
rule.

1. As the control, one object is restored for one day. A read must return its data.
2. The trigger is a request to restore the other object for zero days.
3. After 20 seconds, in which the gateway looks for work several times, the test asks to
   restore this object for one day. It waits up to one minute until a read returns the
   data.

## Result

- `REPRODUCED`: the first request is accepted, the second one is refused with 409, a
  `HEAD` request still reports a restore that goes on, and no read returns the data.
- `NOT_REPRODUCED`: the first request is refused with 400, and the second one restores the
  object.
- Any other combination fails the run.

## Not covered

A cloud tier in another cluster, and a restore through a read.
