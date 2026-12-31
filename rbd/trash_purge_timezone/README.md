# Python RBD trash purge across client timezones

## Defect

The Python binding can interpret the UTC fields of an aware cutoff as local
time through `time.mktime(expire_ts.timetuple())` (Ceph Tracker 80938).
See `RBD.trash_purge` in `src/pybind/rbd/rbd.pyx`. The method is absent
in v13.2.0 and already uses this conversion in v14.2.0. The same expression
appears in v19.2.8, v20.2.6 and v21.2.2.

## Procedure

Run `./experiment run rbd/trash_purge_timezone` with Linux Docker.
The official image supplies Python, rados and rbd. POSIX TZ strings set
fixed offsets in client processes without changing the host clock.

Each client timezone has a pool of its own. A UTC client moves four images
to its trash with delays of 10 minutes, 6 hours, 15 hours and 30 hours. The
UTC-aware cutoff is ten hours after the moves. Every deadline must be
at least 30 minutes from the cutoff and from the cutoff read nine hours
early or late. The test verifies the original entries and the local
conversion of the client before comparing the surviving IDs, names and
deadlines.

| Client | Instant reading keeps | Local reading keeps |
| --- | --- | --- |
| UTC | 15h, 30h | 15h, 30h |
| UTC+9 | 15h, 30h | 6h, 15h, 30h |
| UTC-9 | 15h, 30h | 30h |

## Result

The UTC client is the control and must keep the instant set. REPRODUCED
means the other two clients kept the set predicted by their local reading.
NOT_REPRODUCED requires both to keep exactly the instant set. Any other
result, and different results of the two clients, fail the run.

## Not covered

This covers explicit UTC-aware cutoffs only, excluding naive datetimes,
daylight saving transitions and scheduled or threshold-based purges.
