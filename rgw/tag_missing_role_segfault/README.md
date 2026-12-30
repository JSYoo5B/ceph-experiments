# TagRole on a missing role by an RGW administrator

## Defect

`TagRole` with the name of a role that does not exist must fail with
`NoSuchEntity`. In the affected versions the request of a user with the admin
flag crashes radosgw (Ceph Tracker 64232).

`RGWRestRole::verify_permission` in
[v18.2.8 rgw_rest_role.cc](https://github.com/ceph/ceph/blob/v18.2.8/src/rgw/rgw_rest_role.cc)
loads the role. If there is none, the check fails and the role object stays
unset. `rgw_process_authenticated` in `src/rgw/rgw_process.cc` overrides a failed
check for an administrator and runs the operation, and `RGWTagRole::execute` then
uses the role object without a test.
[v19.2.0](https://github.com/ceph/ceph/blob/v19.2.0/src/rgw/rgw_rest_role.cc)
loads the role before the permission check, and a missing one ends the request.

Quincy and Reef have no correction. Squid, Tentacle and Umbrella have it from
their first releases. [experiment.json](experiment.json) lists the comparison
set.

## Procedure

```sh
./experiment run rgw/tag_missing_role_segfault
```

One cluster with one OSD and one gateway. The test adds a user with the admin
flag and the `roles` capability, gives the ordinary user the same capability, and
creates a role.

1. As controls, the administrator must be able to tag the existing role, and the
   ordinary user must get `404 NoSuchEntity` for a missing one.
2. The trigger is the request of the administrator for the missing role.
3. The test then reads the state and the log of the gateway container and tags
   the existing role again.

## Result

- `REPRODUCED`: the request got no answer, the gateway ended, and its log reports
  a segmentation fault.
- `NOT_REPRODUCED`: the request answered `404 NoSuchEntity`, and the gateway still
  serves the existing role.
- A gateway that ended for another reason, a lost connection to a running one and
  any other answer fail the run.

## Not covered

System users, for which the gateway overrides the check in the same way, and the
other operations on a role. The test does not restart the crashed gateway.
