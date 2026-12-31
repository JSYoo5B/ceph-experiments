# RGW object lock retention until a date after 2106

## Defect

A version of an object that is locked in compliance mode must stay until its
retention date. The affected versions store a date after February 2106 as one in
the past, so the version can be deleted at once (Ceph Tracker 63537).

`RGWObjectRetention` in
[v18.2.2 rgw_object_lock.h](https://github.com/ceph/ceph/blob/v18.2.2/src/rgw/rgw_object_lock.h)
encodes the date with 32 bits of seconds since 1970. A larger number wraps: the
start of 2124 becomes a day in 1987.
[v18.2.4](https://github.com/ceph/ceph/blob/v18.2.4/src/rgw/rgw_object_lock.h)
encodes the whole number in addition.

Quincy is corrected in 17.2.8 and Reef in 18.2.4.
[experiment.json](experiment.json) lists the comparison set.

## Procedure

```sh
./experiment run rgw/object_lock_date_past_2106
```

One cluster with one OSD and one gateway. For each of two dates the test stores an
object in compliance mode in a new bucket with object lock, reads the retention of
its version, deletes the version by its ID without a bypass header and looks for
it.

1. As the control, a version locked for three years must show its date, and the
   deletion must fail with `403 AccessDenied`.
2. The trigger is the same with the date 2124-01-01.

## Result

- `REPRODUCED`: the version locked until 2124 shows a date in the past, and the
  deletion removed it.
- `NOT_REPRODUCED`: the version shows the date in 2124, the deletion failed with
  `403 AccessDenied`, and the version is still there.
- A wrapped date with a refused deletion, the right date with a successful one and
  any other combination fail the run.

## Not covered

Governance mode, a retention that is set on an existing version and default
retention rules, whose length has a limit of its own.
