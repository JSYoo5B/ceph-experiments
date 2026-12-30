# Listing of delete markers

## Defect

`radosgw-admin bucket radoslist` prints the names of the RADOS objects that belong to a
bucket. A delete marker is only an entry in the index of the bucket. The affected versions
print the name of a head object for it that does not exist (Ceph Tracker 80916). Tools
that use the list then report lost data.

`RGWRadosList::process_bucket` in
[v19.2.8 rgw_orphan.cc](https://github.com/ceph/ceph/blob/v19.2.8/src/rgw/rgw_orphan.cc) looks
for the head object of every entry, and `pop_and_handle_stat_op` prints the name even if
there is none. [v19.2.9](https://github.com/ceph/ceph/blob/v19.2.9/src/rgw/rgw_orphan.cc) skips
delete markers. [v17.2.8](https://github.com/ceph/ceph/blob/v17.2.8/src/rgw/rgw_orphan.cc)
prints only the names of heads that it finds.

Quincy, Reef up to 18.2.7 and Squid up to 19.2.2 do not have the defect. Reef has it in
18.2.8, Squid from 19.2.3 and Tentacle from 20.2.0. Only Squid has a correction, in
19.2.9. Tentacle 20.2.6 and Umbrella 21.2.2 still have the defect.
[experiment.json](experiment.json) lists the comparison set.

## Procedure

```sh
./experiment run rgw/radoslist_names_heads_of_delete_markers
```

One cluster with one OSD and one gateway. The test compares the names of the list with
those that `rados ls` finds for the bucket.

1. A versioned bucket gets one object. As the control, both must be equal.
2. The trigger is a delete without a version, which adds a delete marker.

## Result

- `REPRODUCED`: the list has the name of a head object for the version of the delete
  marker, and no object has this name.
- `NOT_REPRODUCED`: both are equal.
- Any other difference fails the run.

## Not covered

The tool `rgw-gap-list`, which uses the list.
