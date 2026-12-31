# AssumeRole of a missing role by an RGW administrator

## Defect

`AssumeRole` with the ARN of a role that does not exist must fail with
`NoSuchEntity`. In the affected versions the request of a user with the admin
flag crashes radosgw (Ceph Tracker 75569).

The permission check of the STS API loads the role. If there is none, the check
fails and the role object stays unset. `rgw_process_authenticated` in
[v19.2.6 rgw_process.cc](https://github.com/ceph/ceph/blob/v19.2.6/src/rgw/rgw_process.cc)
overrides every failed check for an administrator and runs the operation.
`STSService::assumeRole` in
[v19.2.6 rgw_sts.cc](https://github.com/ceph/ceph/blob/v19.2.6/src/rgw/rgw_sts.cc)
then reads the role object without a test.
[v19.2.7](https://github.com/ceph/ceph/blob/v19.2.7/src/rgw/rgw_sts.cc) loads
the role there and returns the error.

Quincy and Reef have no correction, and Squid is corrected in 19.2.7. Tentacle
does not crash from 20.2.0, although its `assumeRole` has the same test only from
20.2.3: [v20.2.0 rgw_process.cc](https://github.com/ceph/ceph/blob/v20.2.0/src/rgw/rgw_process.cc)
overrides only a denied permission, and a missing role is another error.
[experiment.json](experiment.json) lists the comparison set.

## Procedure

```sh
./experiment run rgw/sts_assume_missing_role_by_admin_crashes
```

Each case starts one cluster with one OSD and one gateway with the STS API, because the
trigger ends the gateway. The test adds a user with the admin flag and a role that every
user may assume. The administrator must be able to assume it.

1. As the control, an ordinary user must get `404 NoSuchEntity` for a missing role.
2. The trigger is the request of the administrator for the missing role.

After the request the test reads the state and the log of the gateway container, and the
administrator assumes the existing role again.

## Result

- `REPRODUCED`: the request got no answer, the gateway ended, and its log reports
  a segmentation fault.
- `NOT_REPRODUCED`: the request answered `404 NoSuchEntity`, and the gateway still
  serves the existing role.
- A gateway that ended for another reason, a lost connection to a running one and
  any other answer fail the run.

## Not covered

System users, for which the gateway overrides the check in the same way, and
`AssumeRoleWithWebIdentity`. The test does not restart the crashed gateway.
