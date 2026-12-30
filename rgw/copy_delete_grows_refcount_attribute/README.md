# References of copied objects

## Defect

A copy of an object in RGW shares the tail objects of its source. Each tail object has the
attribute `refcount` with a reference for every copy. When a copy is deleted, the affected
versions move its reference to a list of retired ones in the same attribute and never
remove it (Ceph Tracker 81312). The attribute grows with every copy, and each change
writes all of it to the log of the placement group.

`cls_rc_refcount_put` in
[v19.2.8 cls_refcount.cc](https://github.com/ceph/ceph/blob/v19.2.8/src/cls/refcount/cls_refcount.cc)
adds the reference to `retired_refs`.
[v19.2.9](https://github.com/ceph/ceph/blob/v19.2.9/src/cls/refcount/cls_refcount.cc) clears the
list when it knows who owns the first reference.

Squid is corrected in 19.2.9 and Umbrella in 21.2.1. Quincy, Reef and Tentacle up to
20.2.6 have no correction.
[experiment.json](experiment.json) lists the comparison set.

## Procedure

```sh
./experiment run rgw/copy_delete_grows_refcount_attribute
```

One cluster with one OSD and one gateway. An object of 8 MiB has one tail object. A round
copies it to another key, deletes the copy and collects all garbage.

1. As controls, the tail object must have no attribute `refcount` before the first copy.
   An object of 4 bytes has no tail object, and must not have the attribute after a round.
2. The test measures the attribute after one round. It must exist, which shows that the
   copy shared the tail object. The size is that of the stored value and not of the text
   that `rados getxattr` prints for this attribute.
3. The trigger is 500 more copies and deletes. The test then collects all garbage and
   measures the attribute again.

## Result

- `REPRODUCED`: the attribute has grown by at least 16 bytes for each copy.
- `NOT_REPRODUCED`: it has grown by less than 64 bytes in all.
- Any other growth fails the run.

## Not covered

A data pool with erasure coding, and the memory that the OSD uses for its logs.
