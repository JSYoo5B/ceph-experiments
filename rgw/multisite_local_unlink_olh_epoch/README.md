# Current version after deletes in another zone

## Defect

The bucket index has an epoch for the current version of each object. A version from
another zone becomes the current one only if its epoch is not lower. In the affected
versions each delete of a version adds one to the epoch of the zone in which it happens,
even if the deleted version is an old one. A newer version that the other zone wrote
meanwhile then arrives with a lower epoch (Ceph Tracker 75340). The zone stores it, but
keeps an older version as the current one, so that the zones return different data for the
same object.

`rgw_bucket_unlink_instance` in
[v20.2.6 cls_rgw.cc](https://github.com/ceph/ceph/blob/v20.2.6/src/cls/rgw/cls_rgw.cc) calls
`start_modify`, which increments the epoch.
[v21.2.0](https://github.com/ceph/ceph/blob/v21.2.0/src/cls/rgw/cls_rgw.cc) uses the time as the
epoch, and a delete does not raise the one of the object.

Umbrella has the correction from 21.2.0. The older series have none up to Quincy 17.2.8,
Reef 18.2.8, Squid 19.2.9 and Tentacle 20.2.6.
[experiment.json](experiment.json) lists the comparison set.

## Procedure

```sh
./experiment run rgw/multisite_local_unlink_olh_epoch
```

Two clusters with one gateway each are the two zones of one zonegroup. They share a
versioned bucket.

1. The test uploads three versions of two objects to the master zone and waits until the
   secondary zone returns the third ones. It must also have the two older versions of the
   object that gets the deletes.
2. It cuts the link of the secondary gateway to the other zone. Clients still reach both
   gateways. The master zone gets a fourth version of both objects.
3. The trigger is the delete of the two oldest versions of one object in the secondary
   zone, which must not have them afterwards. The other object is the control and has no
   deletes.
4. The test restores the link and waits until the secondary zone has both fourth versions.
   The control must then have the fourth version as the current one in both zones. The
   other object has one more minute for this.

## Result

- `REPRODUCED`: the secondary zone has the fourth version of the object, but returns the
  third one, while the master zone returns the fourth.
- `NOT_REPRODUCED`: both zones return the fourth version.
- Any other combination fails the run.

## Not covered

Deletes of the current version, delete markers, and later uploads that repair the object.
