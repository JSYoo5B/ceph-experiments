# Removal of a bucket with copied objects

## Defect

A copy of a large object in the same zone shares most of its data with the source.
`radosgw-admin bucket rm --purge-objects --bypass-gc` removes a bucket without the garbage
collection. If the bucket has such copies, the affected versions also remove the data of
the sources in other buckets (Ceph Tracker 73348).

The shared RADOS objects have a list of their users. `RadosBucket::remove_bucket_bypass_gc` in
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

One cluster with one OSD and one gateway. The test removes the copies of two objects in
different ways. It stores each object of 10 MiB and copies it into a bucket of its own.
The object must be complete and share RADOS objects with its copy, which
`radosgw-admin bucket radoslist` lists for both buckets. The removals use one cluster,
because neither changes it for the other.

1. As the control, one copy is removed with its bucket and without `--bypass-gc`, and the
   garbage collection runs. The source must still have its data.
2. The trigger is the removal of the other bucket with `--bypass-gc`. The test then reads
   the source and looks for the shared RADOS objects.

After each removal, another object without a copy must still be complete. This shows that
the gateway works.

## Result

- `REPRODUCED`: the shared RADOS objects are gone. A `HEAD` request still finds the source,
  and a read of it has the status 200, but ends or stops after the start of the data.
- `NOT_REPRODUCED`: the RADOS objects exist, and a read of the source returns the data.
- Any other answer fails the run, and so does an object without a copy that is not
  complete.

## Not covered

Objects of a multipart upload, and copies between storage classes, which share no data.
