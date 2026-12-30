# Deleted role in the other zone

## Defect

A user can assume an IAM role and gets temporary credentials for it. The zones of
an RGW realm replicate their roles. In the affected versions the deletion of a role
stays in the zone where it was made (Ceph Tracker 63755). The other zone still
gives out credentials for the deleted role.

A zone learns from the metadata log what it has to fetch or delete.
`RadosRole::delete_obj` in
[v18.2.4 rgw_sal_rados.cc](https://github.com/ceph/ceph/blob/v18.2.4/src/rgw/driver/rados/rgw_sal_rados.cc)
removes the objects of the role without an entry in this log.
[v18.2.5](https://github.com/ceph/ceph/blob/v18.2.5/src/rgw/driver/rados/rgw_sal_rados.cc)
writes one.

The defect came with the replication of roles in Quincy 17.2.6. Quincy has no
correction. Reef is corrected in 18.2.5, and Squid has the correction from its
first release. [experiment.json](experiment.json) lists the comparison set.

## Procedure

```sh
./experiment run rgw/role_delete_not_replicated
```

Two clusters with one OSD and one gateway each are the zones `first` and `second`
of one zonegroup. `first` is the metadata master. One user manages the roles, and
the trust policy of the role lets another one assume it.

1. As controls, `GetRole` and `AssumeRole` must succeed in the second zone after
   the role was created in the first one.
2. The trigger is `DeleteRole` in the first zone.
3. As a control, a role that is created after this must reach the second zone. The
   sync status must report that this zone has caught up.
4. The test sends `GetRole` to the second zone for up to a minute until it answers
   `404`, and then `AssumeRole`. As a control, `GetRole` in the first zone must
   answer `404`.

The credentials do not appear in the log.

## Result

- `REPRODUCED`: both requests succeed in the second zone.
- `NOT_REPRODUCED`: `GetRole` answers `404`, and `AssumeRole` is refused.
- Any other combination fails the run.

## Not covered

The use of the credentials, a bucket policy that names the role, and a deletion in
the zone that is not the metadata master.
