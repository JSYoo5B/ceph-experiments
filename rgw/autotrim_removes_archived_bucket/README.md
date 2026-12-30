# Autotrim in an archive zone

## Defect

An archive zone keeps the buckets that are deleted in the other zones. It has a renamed
copy of such a bucket, and also the metadata of the instance under the original name.
Since Tentacle a deletion adds a log of the type `Deleted` to this instance, and the trim
of the bucket index logs removes the instance when no zone needs its log any more. The
gateway of an archive zone never runs this trim. The affected versions of `radosgw-admin
bilog autotrim` run it there too, and remove the instance under the original name (Ceph
Tracker 78364). The renamed copy has no such log and stays.

`BucketTrimInstanceCR::operate` in
[v20.2.4 rgw_trim_bilog.cc](https://github.com/ceph/ceph/blob/v20.2.4/src/rgw/driver/rados/rgw_trim_bilog.cc)
removes the instance. The handling of `OPT::BILOG_AUTOTRIM` in
[v20.2.5 radosgw-admin.cc](https://github.com/ceph/ceph/blob/v20.2.5/src/rgw/radosgw-admin/radosgw-admin.cc)
refuses the command in a zone that does not export data.

Squid also runs the command in an archive zone, but it has no logs of the type `Deleted`,
so that its trim never removes an instance. Tentacle has the defect from 20.2.0 to 20.2.4,
and Umbrella has the correction from 21.2.0.
[experiment.json](experiment.json) lists the comparison set.

## Procedure

```sh
./experiment run rgw/autotrim_removes_archived_bucket
```

Two clusters with one OSD, one gateway and one zone each. The test changes the second zone
to an archive zone.

1. The test creates a bucket with three objects in the normal zone and waits until the
   archive zone has the bucket and its instance. A zone that gets the instance only after
   the deletion adds no log of the type `Deleted`. The test does not wait for the objects.
   It then deletes the objects and the bucket in the normal zone.
2. The test waits until the archive zone has renamed its copy. If the normal zone has
   added a log of the type `Deleted` to its instance, an instance of the archive zone must
   have one too. Without it there is nothing that the trim can remove, as in Squid.
3. As the control, the command must work in the normal zone, and the archive zone must
   still have all its instances of the bucket.
4. The trigger is the command in the archive zone, up to five times.

## Result

- `REPRODUCED`: the command succeeds, and an instance of the bucket is gone.
- `NOT_REPRODUCED`: all instances are still there. The command succeeds each time, as in
  Squid, or it refuses to run in a zone that does not export data, as in the corrected
  versions.
- Any other result, and any other error of the command, fail the run.

## Not covered

The option `--yes-i-really-mean-it` of the corrected command, and the objects of the
bucket.
