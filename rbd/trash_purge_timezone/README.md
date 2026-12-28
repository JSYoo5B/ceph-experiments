# Python RBD trash purge across client timezones

## Defect

The Python binding can interpret the UTC fields of an aware cutoff as local
time through `time.mktime(expire_ts.timetuple())` (Ceph Tracker 80938).
See `RBD.trash_purge` in `src/pybind/rbd/rbd.pyx`. The method is absent
in v13.2.0 and already uses this conversion in v14.2.0. The same expression
appears in v19.2.8, v20.2.6 and v21.2.2.

## Procedure

Run `go run ./cmd/experiment run rbd/trash_purge_timezone` with Linux Docker.
The official image supplies Python, rados and rbd. POSIX TZ strings set
fixed offsets in client processes without changing the host clock.

A UTC client moves four images per pool into three separate trash lists
with delays of 10 minutes, 6 hours, 15 hours and 30 hours. The common
UTC-aware cutoff is ten hours after the final move. Every deadline must be
at least 30 minutes from all three candidate cutoffs. The test verifies
the original entries, process offset and local conversion before comparing
the surviving IDs, names and deadlines.

| Client | Instant reading keeps | Local reading keeps |
| --- | --- | --- |
| UTC | 15h, 30h | 15h, 30h |
| UTC+9 | 15h, 30h | 6h, 15h, 30h |
| UTC-9 | 15h, 30h | 30h |

## Result

UTC must pass first. REPRODUCED means at least one other client kept the
set predicted by its local reading. NOT_REPRODUCED requires both to keep
exactly the instant set. Any other result fails the test.

## Not covered

This covers explicit UTC-aware cutoffs only, excluding naive datetimes,
daylight saving transitions and scheduled or threshold-based purges.
