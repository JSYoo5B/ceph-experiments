# User quota of a bucket owner and another writer

## Defect

A user quota limits what a user may store in all buckets that the user owns. It
must also count when somebody else stores an object in such a bucket. In the
affected versions another user can go on after the owner reached the quota
(Ceph Tracker 58725).

`RadosBucket::check_quota` in
[v17.2.6 rgw_sal_rados.cc](https://github.com/ceph/ceph/blob/v17.2.6/src/rgw/rgw_sal_rados.cc)
takes the limit of the bucket owner, but the usage of the user who sends the
request. [v17.2.7](https://github.com/ceph/ceph/blob/v17.2.7/src/rgw/rgw_sal_rados.cc)
takes the usage of the owner.

Quincy is corrected in 17.2.7, and Reef has the correction from its first
release. [experiment.json](experiment.json) lists the comparison set.

## Procedure

```sh
./experiment run rgw/user_quota_checked_against_writer_stats
```

One cluster with one OSD, one gateway and two users. The first one owns a bucket,
whose policy lets the second one store objects, and has a user quota of four
objects.

1. The owner stores four objects. As a control, a fifth one must be refused with
   `403 QuotaExceeded`.
2. The trigger is three uploads of the other user into the bucket.
3. The test then counts the objects of the bucket.

## Result

- `REPRODUCED`: all three uploads were stored, and the bucket has seven objects.
- `NOT_REPRODUCED`: all three were refused with `403 QuotaExceeded`, and the
  bucket has four objects.
- Any other answer and a count that contradicts the answers fail the run.

## Not covered

The opposite case, a writer with more data of its own than the quota of the owner
allows. The quota of the size and several gateways, whose caches can differ.
