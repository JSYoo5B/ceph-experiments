# DeleteObjects with a version and one that does not exist

## Defect

A `DeleteObjects` request can name several versions of a key. If the last one does
not exist, the affected versions report the others as deleted, but do not remove their
data. Such a version is gone from the listing, and a client that knows its ID can still
read it (Ceph Tracker 80886).

A key with versions has a head that points to the current one. To update it only once,
`RGWDeleteMultiObj` in
[v20.2.6 rgw_op.cc](https://github.com/ceph/ceph/blob/v20.2.6/src/rgw/rgw_op.cc)
deletes all entries of a key except the last one with a flag that skips the update. The
update also removes the data of the deleted versions. The last entry should do it for
all, but a version that does not exist causes none.
[v21.2.1](https://github.com/ceph/ceph/blob/v21.2.1/src/rgw/rgw_op.cc) updates the head
of each key after its last entry.

Squid has the defect from 19.2.4 and Tentacle from 20.2.1, and both have no correction.
Umbrella has it in 21.2.0 and is corrected in 21.2.1. Older releases update the head for
each entry. [experiment.json](experiment.json) lists the comparison set.

## Procedure

```sh
./experiment run rgw/multi_delete_leaves_version_readable
```

One cluster with one OSD and one gateway, and a bucket with versioning. Each case has a
key of its own with two versions, and one request deletes the newer one. The gateway must
report every entry as deleted, and the listing must then have only the older version.

1. As controls, a request with only the newer version, and one that names it after a
   version that does not exist, must make the newer version unreadable.
2. The trigger is a request that names the newer version first and then one that does
   not exist.

The test reads the newer version by its ID right after the request. The older one must
keep its data.

## Result

- `REPRODUCED`: the deleted version still has its data.
- `NOT_REPRODUCED`: a read of the deleted version gets the status 404.
- Any other answer fails the run.

## Not covered

A read without a version ID. In the affected versions it can return the deleted version
after `rgw_olh_pending_timeout_sec`, which is one hour. The test does not send a last
entry that fails for another reason, such as a wrong ETag.
