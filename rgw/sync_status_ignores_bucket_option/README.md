# Sync status of one bucket

## Defect

`radosgw-admin sync status` shows the state of the replication of a whole zone, and
`radosgw-admin bucket sync status` that of one bucket. The affected versions accept the
option `--bucket` for the first command too, but ignore it (Ceph Tracker 77293). The
answer seems to be about the bucket, even if this bucket does not exist.

The handling of `OPT::SYNC_STATUS` in
[v19.2.8 rgw_admin.cc](https://github.com/ceph/ceph/blob/v19.2.8/src/rgw/rgw_admin.cc)
does not look at the option.
[v19.2.9](https://github.com/ceph/ceph/blob/v19.2.9/src/rgw/rgw_admin.cc) refuses it and
names the other command.

Squid is corrected in 19.2.9. Quincy, Reef, Tentacle up to 20.2.6 and Umbrella up to
21.2.2 have no correction.
[experiment.json](experiment.json) lists the comparison set.

## Procedure

```sh
./experiment run rgw/sync_status_ignores_bucket_option
```

Two clusters with one OSD and one gateway each are two zones of one zonegroup. The test
runs all commands in the second zone.

1. As controls, `sync status` without the option must print the state of the zone, and
   `bucket sync status` must fail for a bucket that does not exist.
2. The trigger is `sync status` with `--bucket` and the name of this bucket.

## Result

- `REPRODUCED`: the command succeeds and prints the state of the zone.
- `NOT_REPRODUCED`: the command fails and names `bucket sync status`.
- Any other answer fails the run.

## Not covered

The commands `metadata sync status` and `data sync status`.
