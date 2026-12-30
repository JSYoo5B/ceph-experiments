# RGW copy of an object onto itself by a system user

## Defect

A copy of an object onto itself must change something, such as its metadata. The
gateway refuses it otherwise with `400 InvalidRequest`. In the affected versions
such a copy crashes radosgw when a system user or an administrator sends it
(Ceph Tracker 58035).

`RGWCopyObj::verify_permission` in
[v17.2.8 rgw_op.cc](https://github.com/ceph/ceph/blob/v17.2.8/src/rgw/rgw_op.cc)
reads the source object, finds the error in the check of the storage class and
returns before it sets up the destination bucket. `rgw_process_authenticated` in
`src/rgw/rgw_process.cc` overrides a failed permission check for these users and
runs the copy, which then uses the bucket that is not there.

[v18.2.0](https://github.com/ceph/ceph/blob/v18.2.0/src/rgw/rgw_op.cc) finds the
same error and overrides it too, but the copy uses the bucket and the object of the
request, which are there before the permission check. Reef and Squid therefore make
the copy and answer 200. Tentacle refuses it with `400 InvalidRequest`, because
[v20.2.0 rgw_process.cc](https://github.com/ceph/ceph/blob/v20.2.0/src/rgw/rgw_process.cc)
overrides only errors about permissions.

Quincy has no correction. Reef, Squid and Tentacle have it from their first
releases. [experiment.json](experiment.json) lists the comparison set.

## Procedure

```sh
./experiment run rgw/admin_copy_to_self_crash
```

One cluster with one OSD and one gateway. The test adds a system user, and each
user has a bucket with one object.

1. As controls, the ordinary user must get `400 InvalidRequest` for a copy of its
   object onto itself, and the system user must be able to copy its object to
   another key.
2. The trigger is a copy of the object of the system user onto itself without a
   metadata directive.
3. The test then reads the state and the log of the gateway container and gets
   the object.

## Result

- `REPRODUCED`: the copy got no answer, the gateway ended, and its log reports a
  segmentation fault.
- `NOT_REPRODUCED`: the gateway made the copy, as Reef and Squid do, or refused it
  with `400 InvalidRequest`, as Tentacle does. The object has the same bytes as
  before.
- A gateway that ended for another reason, a lost connection to a running one and
  any other answer fail the run.

## Not covered

A user with the admin flag, for which the gateway overrides the check in the same
way. The test does not restart the crashed gateway.
