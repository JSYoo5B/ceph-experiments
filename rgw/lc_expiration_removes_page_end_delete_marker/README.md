# Lifecycle and a delete marker at the end of a page

## Defect

A deleted object in a versioned bucket has a delete marker above its older
versions. Lifecycle removes a marker that has no versions below it. In the
affected versions it also removes one that is the last entry of a page of its
listing, whatever the rule says. The older version becomes the current one, and
the deleted object can be read again (Ceph Tracker 55168).

`LCOpAction_CurrentExpiration::check` in
[v17.2.8 rgw_lc.cc](https://github.com/ceph/ceph/blob/v17.2.8/src/rgw/rgw_lc.cc)
compares the key of the marker with the next one. The last entry of a page has no
next key, which it takes for a marker without versions.
[v18.2.0](https://github.com/ceph/ceph/blob/v18.2.0/src/rgw/rgw_lc.cc) keeps a
marker that has no next key, also one without versions below it.

Quincy has no correction, and Reef has it from its first release.
[experiment.json](experiment.json) lists the comparison set.

## Procedure

```sh
./experiment run rgw/lc_expiration_removes_page_end_delete_marker
```

One cluster with one OSD, one gateway and two versioned buckets, one for each case.
`rgw_lc_debug_interval` shortens a day of a lifecycle rule to two seconds, and
lifecycle runs only when the test starts it. It lists 1000 entries at once.

1. One bucket has 999 objects before the deleted one, so that the delete marker is
   entry 1000. Lifecycle does not sort the keys but reads one index shard after
   another, so the name of the deleted object is one that belongs to the last
   shard. The test requires this position in a listing with `allow-unordered`. The
   other bucket has 9 objects.
2. The trigger is one pass of lifecycle for the bucket with a rule that expires
   these objects after 1000 days, which last 2000 seconds here. As a control, a
   second rule must expire another object of the bucket after one day.
3. The test looks for the markers and gets the deleted objects. As a control, the
   marker in the middle of a page must be there.

## Result

- `REPRODUCED`: the marker at the end of the page is gone, and the object can be
  read.
- `NOT_REPRODUCED`: the marker is there, and the object cannot be found.
- Any other combination fails the run.

## Not covered

Rules with `ExpiredObjectDeleteMarker`, which are a separate path.
