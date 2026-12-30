# Autotrim in an archive zone

## Defect

An archive zone keeps the buckets that are deleted in the other zones under a new name.
Since Tentacle a deletion adds a log of the type `Deleted` to the instance of the bucket,
and the trim of the bucket index logs removes the instance when no zone needs its log any
more. The gateway of an archive zone never runs this trim. The affected versions of
`radosgw-admin bilog autotrim` run it there too, and remove the instance that has this log
(Ceph Tracker 78364).

Which instance has the log depends on the order in which the archive zone syncs the
deletion. The mark of the instance and the removal of the bucket are separate entries:

- If the mark arrives before the rename, the copy gets the log together with the rest of
  the instance, and the original instance goes away. By the source, the trim then removes
  the renamed copy, which is the archived bucket itself.
- If the mark arrives during the rename, the copy does not have the log. The original
  instance has it and stays next to the copy. The trim removes the original instance.

`RGWBucketInstanceMetadataHandler::put_prepare` and
`RGWArchiveBucketMetadataHandler::remove` in
[v20.2.4 rgw_bucket.cc](https://github.com/ceph/ceph/blob/v20.2.4/src/rgw/driver/rados/rgw_bucket.cc)
add the log and rename the bucket.

`BucketTrimInstanceCR::operate` in
[v20.2.4 rgw_trim_bilog.cc](https://github.com/ceph/ceph/blob/v20.2.4/src/rgw/driver/rados/rgw_trim_bilog.cc)
looks only at the log and not at the name. The handling of `OPT::BILOG_AUTOTRIM` in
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
   have one too, under either name. Without it there is nothing that the trim can remove,
   as in Squid.
3. As the control, the command must work in the normal zone, and the archive zone must
   still have all its instances of the bucket.
4. The trigger is the command in the archive zone, up to five times.

## Result

- `REPRODUCED`: the command succeeds, and an instance of the bucket is gone, under either
  name.
- `NOT_REPRODUCED`: all instances are still there. The command succeeds each time, as in
  Squid, or it refuses to run in a zone that does not export data, as in the corrected
  versions.
- Any other result, and any other error of the command, fail the run.

## Not covered

The option `--yes-i-really-mean-it` of the corrected command, and the objects of the
bucket. The test does not control which of the two instances has the log.
