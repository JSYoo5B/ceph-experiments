# Recovery limit of a custom mClock profile after the return to a built-in one

## Defect

The scheduler of an OSD shares its bandwidth between clients and recovery. An mClock
profile sets the shares, and the profile `custom` takes them from options. An administrator
can return to a built-in profile by the removal of all these options. If the profile is
removed first, the affected versions keep the custom shares until the OSD restarts
(Ceph Tracker 84391). The OSD reports the values of the built-in profile, but a low limit
still stops the recovery.

The removal of the profile changes the scheduler while the other options still have the
custom values. `mClockScheduler::handle_conf_change` in
[v20.2.6 mClockScheduler.cc](https://github.com/ceph/ceph/blob/v20.2.6/src/osd/scheduler/mClockScheduler.cc)
passes later changes of these options to the scheduler only in the profile `custom`.
[v21.2.0](https://github.com/ceph/ceph/blob/v21.2.0/src/common/mclock_common.cc) does so
after each change.

Quincy, Reef, Squid and Tentacle have the defect, and no release with the correction.
Umbrella has the correction from 21.2.0. [experiment.json](experiment.json) lists the
comparison set.

## Procedure

```sh
./experiment run osd/mclock_limit_stays_after_profile_change
```

Each case has a cluster with three OSDs and a pool with one placement group, two copies and
128 objects of 4 MiB. The test sets the profile `custom` with a very low limit for the
recovery. The reservation gets the same value, because an OSD serves reserved work without
regard to the limit. Then it removes the options one by one, waits each time until all OSDs
report the change, and raises the number of copies to three.

1. As the first control, no option is removed. The recovery must stop at the limit.
2. As the second control, the profile is removed last. The recovery must end.
3. The trigger is the removal of the profile before the limit and the reservation.

In the cases with a removal the OSDs report the same values as before the change.

## Result

- `REPRODUCED`: at least half of the third copies are missing after a minute.
- `NOT_REPRODUCED`: all objects have three copies within a minute.
- A recovery that is between these fails the run.

## Not covered

The restart of the OSDs as a workaround, and the shares of clients and of other background
work.
