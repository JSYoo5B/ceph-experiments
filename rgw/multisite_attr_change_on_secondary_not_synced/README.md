# Replication of changed attributes back to the first zone

## Defect

If the tags or the access control list of an object are changed in a zone that got the
object by replication, the change does not reach the zone where the object was stored
(Ceph Tracker 72950). An object that is made private in one zone stays public in the
other.

An object has a list of the zones that it was copied from. `RGWGetObj::execute` in
[v19.2.9 rgw_op.cc](https://github.com/ceph/ceph/blob/v19.2.9/src/rgw/rgw_op.cc)
refuses to send it to a zone in this list. In the affected versions the list stays when
the attributes change. `RGWRados::set_attrs` in
[v21.2.0 rgw_rados.cc](https://github.com/ceph/ceph/blob/v21.2.0/src/rgw/driver/rados/rgw_rados.cc)
removes it then.

From the source, Reef has this check from 18.2.0. Reef, Squid and Tentacle have no correction, and Umbrella
has it from its first release.

The experiment can tell the defect apart only from 18.2.5. In Quincy, which does not have
the check, and from the source also in 18.2.0 to 18.2.4 a change of the attributes keeps the modification time of
the object, for example in
[v17.2.8 rgw_sal_rados.cc](https://github.com/ceph/ceph/blob/v17.2.8/src/rgw/rgw_sal_rados.cc).
The other zone then takes its object for the same one, no change arrives in any direction,
and the control fails.
[v18.2.5](https://github.com/ceph/ceph/blob/v18.2.5/src/rgw/driver/rados/rgw_sal_rados.cc)
adds a nanosecond to the time.
[experiment.json](experiment.json) lists the comparison set.

## Procedure

```sh
./experiment run rgw/multisite_attr_change_on_secondary_not_synced
```

Two clusters with one OSD and one gateway each are the zones `first` and `second` of one
zonegroup. Three public objects are stored with a tag, and the test waits until both
zones have them. A change gives an object another tag and makes it private.

1. The trigger is a change in the second zone of an object that was stored in the first
   one.
2. As controls, an object stored in the first zone is changed there, and one stored in
   the second zone is changed there. Both changes must reach the other zone within five
   minutes.
3. The first change gets one minute more after the controls.

## Result

- `REPRODUCED`: the object still has the old tag and is public in the first zone.
- `NOT_REPRODUCED`: it has the new tag and is private there.
- Any other state fails the run.

## Not covered

Other attributes, for example object lock, and more than two zones.
