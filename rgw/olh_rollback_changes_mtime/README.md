# Time of an object after a failed write

## Defect

An object from the time before versioning is the `null` version of its key. A write of a
new version first adds a mark to this object, and removes the mark if it then fails. In
the affected versions this removal changes the modification time of the object (Ceph
Tracker 81668). The object and the index of the bucket then have different times.

`RGWRados::olh_cancel_modification` in
[v20.2.6 rgw_rados.cc](https://github.com/ceph/ceph/blob/v20.2.6/src/rgw/driver/rados/rgw_rados.cc)
removes the attribute without a time, so that the OSD sets the current one.
[v21.2.1](https://github.com/ceph/ceph/blob/v21.2.1/src/rgw/driver/rados/rgw_rados.cc) writes
the old time with the removal.

Quincy has the defect from 17.2.7, the first release with this function. Before that a
failed write, by the source, left the mark on the object and did not change its time.
Umbrella is corrected in 21.2.1. The older series have no correction up to Quincy 17.2.8,
Reef 18.2.8, Squid 19.2.9 and Tentacle 20.2.6.
[experiment.json](experiment.json) lists the comparison set.

## Procedure

```sh
./experiment run rgw/olh_rollback_changes_mtime
```

One cluster with one OSD and one gateway. An object is uploaded before the bucket gets
versioning.

1. As the control, `HeadObject` of the version `null` and `ListObjectVersions` must give
   the same time.
2. The test sets `rgw_debug_inject_set_olh_err`, with which the gateway fails between the
   mark and the entry in the index. The trigger is an upload of the key, which must fail.
   It comes at least three seconds after the first upload.
3. The test clears the option and reads both times again.

## Result

- `REPRODUCED`: `HeadObject` gives a later time, and the list the first one.
- `NOT_REPRODUCED`: both still give the first time.
- Any other combination fails the run.

## Not covered

Quincy up to 17.2.6, which has no option to inject the error, and a lifecycle transition
of the object, which the different times stop.
