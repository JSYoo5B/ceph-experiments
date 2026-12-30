# RGW list of more buckets than one chunk

## Defect

`ListBuckets` must return all buckets of a user. The affected versions return
only the first `rgw_list_buckets_max_chunk` of them, 1000 by default, and the
answer does not show that there are more (Ceph Tracker 57901).

`RGWListBuckets::execute` in
[v17.2.5 rgw_op.cc](https://github.com/ceph/ceph/blob/v17.2.5/src/rgw/rgw_op.cc)
reads the buckets in chunks while the last one was truncated, but never takes
this from the chunk, so it stops after the first one.
[v17.2.6](https://github.com/ceph/ceph/blob/v17.2.6/src/rgw/rgw_op.cc) does.

Quincy is corrected in 17.2.6, and Reef has the correction from its first
release. [experiment.json](experiment.json) lists the comparison set.

## Procedure

```sh
./experiment run rgw/list_buckets_truncated
```

One cluster with one OSD, one gateway with `rgw_list_buckets_max_chunk` at 5, and
one user.

1. As a control, `ListBuckets` must return all of 4 buckets.
2. The user creates 8 more. As a control, `radosgw-admin bucket list` must show
   all 12.
3. The trigger is another `ListBuckets`.

## Result

- `REPRODUCED`: the list has the first 5 of the 12 buckets.
- `NOT_REPRODUCED`: the list has all 12 buckets.
- Any other list fails the run.

## Not covered

The list of containers of the Swift API, and the default chunk of 1000 buckets.
