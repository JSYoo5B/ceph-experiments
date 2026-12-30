# Autotrim in an archive zone

## Defect

An archive zone keeps the buckets that are deleted in the other zones, and also the
metadata of their instances. Since Tentacle the trim of the bucket index logs removes the
instance of a deleted bucket when no zone needs its log any more. The gateway of an
archive zone never runs this trim. The affected versions of `radosgw-admin bilog autotrim`
run it there too, and remove the instance (Ceph Tracker 78364).

`BucketTrimInstanceCR::operate` in
[v20.2.4 rgw_trim_bilog.cc](https://github.com/ceph/ceph/blob/v20.2.4/src/rgw/driver/rados/rgw_trim_bilog.cc)
removes the instance. The handling of `OPT::BILOG_AUTOTRIM` in
[v20.2.5 radosgw-admin.cc](https://github.com/ceph/ceph/blob/v20.2.5/src/rgw/radosgw-admin/radosgw-admin.cc)
refuses the command in a zone that does not export data.

Squid also runs the command in an archive zone, but its trim never removes an instance.
Tentacle has the defect from 20.2.0 to 20.2.4, and Umbrella has the correction from
21.2.0.
[experiment.json](experiment.json) lists the comparison set.

## Procedure

```sh
./experiment run rgw/autotrim_removes_archived_bucket
```

Two clusters with one OSD, one gateway and one zone each. The test changes the second zone
to an archive zone.

1. A bucket with three objects must arrive in the archive zone. The test then deletes it
   in the normal zone, and waits until the archive zone has renamed its copy.
2. As the control, the command must work in the normal zone, and the archive zone must
   still have all its instances of the bucket.
3. The trigger is the command in the archive zone, up to five times.

## Result

- `REPRODUCED`: the command succeeds, and an instance of the bucket is gone.
- `NOT_REPRODUCED`: all instances are still there. The command succeeds in Squid, and the
  corrected versions refuse it.
- Any other result fails the run.

## Not covered

The option `--yes-i-really-mean-it` of the corrected command, and the objects of the
bucket.
