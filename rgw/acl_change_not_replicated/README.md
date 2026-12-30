# ACL of an object in the other zone

## Defect

Two zones of an RGW zonegroup have the same objects. In the affected versions a
change of the ACL of an object stays in the zone where it was made
(Ceph Tracker 64022). An object that was made private there can still be read by
everybody in the other zone.

The other zone gets a log entry for the change and asks for the object only if it
is newer than its copy. `RGWRados::set_attrs` in
[v18.2.4 rgw_rados.cc](https://github.com/ceph/ceph/blob/v18.2.4/src/rgw/driver/rados/rgw_rados.cc)
keeps the modification time, so the answer is that nothing changed. The same function in
[v17.2.7](https://github.com/ceph/ceph/blob/v17.2.7/src/rgw/rgw_rados.cc) sets the current
time. `RadosObject::set_obj_attrs` in
[v18.2.5 rgw_sal_rados.cc](https://github.com/ceph/ceph/blob/v18.2.5/src/rgw/driver/rados/rgw_sal_rados.cc)
adds a nanosecond to the time.

From the source, Quincy has the defect from 17.2.8, without a correction, and Reef from
18.2.0. Reef is corrected in 18.2.5, and Squid has the correction from its first release.
[experiment.json](experiment.json) lists the comparison set.

## Procedure

```sh
./experiment run rgw/acl_change_not_replicated
```

Two clusters with one OSD and one gateway each are the zones `first` and `second`
of one zonegroup.

1. The owner stores an object with the ACL `public-read` in the first zone. The
   test waits until the second zone returns it without credentials.
2. The trigger is the ACL `private` for this object in the first zone.
3. As a control, the owner then stores another public object, which must reach the
   second zone. The sync status must report that this zone has caught up.
4. The test gets the first object without credentials from the second zone, for up
   to a minute until it is refused. As controls, the first zone must refuse this
   request, and the owner must get the object from the second zone.

## Result

- `REPRODUCED`: the second zone returns the object without credentials.
- `NOT_REPRODUCED`: the second zone answers `403`.
- Any other answer fails the run.

## Not covered

Other changes of the attributes, such as tags, and a change in the zone that is
not the metadata master.
