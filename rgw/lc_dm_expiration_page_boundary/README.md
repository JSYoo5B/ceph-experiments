# Lifecycle expiration of a delete marker at the end of a page

## Defect

The lifecycle action `ExpiredObjectDeleteMarker` removes a delete marker if its key has
no other versions. The affected versions also remove one that hides an older version,
if it is the last entry of a page of the listing (Ceph Tracker 73539). The older version
becomes the current one, so a deleted object is back.

Lifecycle reads the versions of a bucket in pages of 1000 entries and compares a marker
with the next entry. `LCObjsLister::next_key_name` in
[v19.2.8 rgw_lc.cc](https://github.com/ceph/ceph/blob/v19.2.8/src/rgw/rgw_lc.cc)
returns none for the last entry of a page, even if more pages follow.
[v19.2.9](https://github.com/ceph/ceph/blob/v19.2.9/src/rgw/rgw_lc.cc) returns the key
of the entry itself then, so the marker is kept.

Quincy and Reef have no correction. Squid is corrected in 19.2.9 and Tentacle in
20.2.2.
[experiment.json](experiment.json) lists the comparison set.

## Procedure

```sh
./experiment run rgw/lc_dm_expiration_page_boundary
```

One cluster with one OSD and one gateway. The test starts the only lifecycle pass.
Lifecycle reads one shard of a bucket index after the other, so the bucket gets an index
with one shard, in which a page ends at a known entry. It has versioning, 997 objects and
these keys:

1. `middle` is deleted, and its entries are in the first page. Its marker must be kept.
2. `target` is deleted. A listing must show that its marker is entry 1000 and its older
   version entry 1001.
3. `z-alone` has only a delete marker. The pass must remove it, which proves that it
   processed both pages.

The trigger is a pass with a rule with `ExpiredObjectDeleteMarker`.

## Result

- `REPRODUCED`: a read of `target` returns the deleted data.
- `NOT_REPRODUCED`: it fails with `NoSuchKey`.
- Any other answer, or a control with another result, fails the run.

## Not covered

Other lifecycle actions at the end of a page, for example an expiration after a number
of days.
