# RGW default retention of more than 24855 days

## Defect

A bucket with object lock can have a default retention in days, which every new
version gets. In the affected versions more than 24855 days give a date that has
already passed. The version is stored as locked in compliance mode and can be
deleted at once (Ceph Tracker 56993).

`RGWObjectLock::get_lock_until_date` in
[v18.2.0 rgw_object_lock.cc](https://github.com/ceph/ceph/blob/v18.2.0/src/rgw/rgw_object_lock.cc)
multiplies the days to seconds in a 32-bit integer, which overflows.
[v18.2.1](https://github.com/ceph/ceph/blob/v18.2.1/src/rgw/rgw_object_lock.cc)
adds a duration in days, and
[v17.2.8](https://github.com/ceph/ceph/blob/v17.2.8/src/rgw/rgw_object_lock.cc)
uses a 64-bit integer.

Quincy is corrected in 17.2.8 and Reef in 18.2.1.
[experiment.json](experiment.json) lists the comparison set.

## Procedure

```sh
./experiment run rgw/object_lock_days_overflow
```

One cluster with one OSD and one gateway. The test uses two buckets with object lock on
this cluster, because neither changes it for the other.

1. As the control, a version stored under a default retention of 10 days in
   compliance mode must show this date, and its deletion must be refused.
2. The trigger is a version stored under a default retention of 25000 days, about
   68 years.

The test reads the retention of each version, deletes it by its ID and gets it
again.

## Result

- `REPRODUCED`: the retention ended by the time of the upload, and the version was
  deleted.
- `NOT_REPRODUCED`: the retention ends 25000 days after the upload, the deletion
  answered `403 AccessDenied`, and the version is there.
- A deletion that contradicts the date and any other date fail the run.

The wrong date depends on the processor, because it follows from the conversion of
a negative number. The test only requires that it has passed.

## Not covered

A retention in years, and dates after 2106, where the date has another limit. The
locked versions stay in the bucket, which goes with the cluster.
