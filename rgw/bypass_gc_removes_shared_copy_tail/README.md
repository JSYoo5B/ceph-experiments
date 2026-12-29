# Removal of a bucket with copied objects

## Defect

A copy of a large object in the same zone shares most of its data with the source.
`radosgw-admin bucket rm --purge-objects --bypass-gc` removes a bucket without the garbage
collection. If the bucket has such copies, the affected versions also remove the data of
the sources in other buckets (Ceph Tracker 73348).

The shared RADOS objects have a list of their users. `RadosBucket::remove_bypass_gc` in
[v18.2.7 rgw_sal_rados.cc](https://github.com/ceph/ceph/blob/v18.2.7/src/rgw/driver/rados/rgw_sal_rados.cc)
deletes them without a look at this list.
[v18.2.8](https://github.com/ceph/ceph/blob/v18.2.8/src/rgw/driver/rados/rgw_sal_rados.cc)
only removes the copy from the list.

Quincy has no correction. Reef is corrected in 18.2.8, Squid in 19.2.4 and Tentacle in
20.2.1.
[experiment.json](experiment.json) lists the comparison set.

## Procedure

```sh
./experiment run rgw/bypass_gc_removes_shared_copy_tail
```

One cluster with one OSD and one gateway. The test stores two objects of 10 MiB and copies
each into a bucket of its own.

1. As the control, the first copy is removed with its bucket and without `--bypass-gc`,
   and the garbage collection runs. The source must still have its data.
2. The trigger is the removal of the other bucket with `--bypass-gc`.

## Result

- `REPRODUCED`: a `HEAD` request still finds the source, but a read of it fails, or
  its answer ends or stops before all data has arrived.
- `NOT_REPRODUCED`: a read of the source returns the data.
- A source that is not found, or has other data of the full length, fails the run.

## Not covered

Objects of a multipart upload, and copies between storage classes, which share no data.
