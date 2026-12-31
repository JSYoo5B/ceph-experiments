# Keys of a user that is created in the secondary zone

## Defect

The admin API of RGW creates a user and returns its keys. A zone that is not the
metadata master forwards the request to the master. In the affected versions it
returns keys that it generated itself, while the user has the keys from the master
(Ceph Tracker 57724). The request succeeds, but the returned keys do not work.

`RGWOp_User_Create::execute` in
[v17.2.6 rgw_rest_user.cc](https://github.com/ceph/ceph/blob/v17.2.6/src/rgw/rgw_rest_user.cc)
ignores the answer of the master and creates the user again with new keys. The
synchronization of the metadata then replaces this user. In
[v17.2.7](https://github.com/ceph/ceph/blob/v17.2.7/src/rgw/rgw_rest_user.cc) the
zone takes the keys from the answer.

Quincy is corrected in 17.2.7, and Reef has the correction from its first release.
[experiment.json](experiment.json) lists the comparison set.

## Procedure

```sh
./experiment run rgw/secondary_zone_user_keys_invalid
```

Two clusters with one OSD and one gateway each are the zones `first` and `second`
of one zonegroup. `first` is the metadata master. In each case a system user with the
capability `users=write` sends a request to the admin API that creates another user and
names no keys. The cases share the clusters, because each has its own users.

1. The control is the request in the first zone, and the trigger the same request in the
   second zone.
2. The test reads the stored keys in the first zone and waits until the second zone
   accepts them. It then compares them with the returned keys and lists the buckets
   with the returned keys in both zones.

In the control, the returned keys must be the stored ones, and both zones must accept them.

The keys do not appear in the log.

## Result

- `REPRODUCED`: the returned keys are not the stored ones, and both zones answer
  `403`.
- `NOT_REPRODUCED`: the returned keys are the stored ones, and both zones accept
  them.
- Any other combination fails the run.

## Not covered

A request that names the keys, and the other requests of the admin API that make
keys.
