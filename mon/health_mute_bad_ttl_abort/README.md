# Health mute with a duration in an unknown unit

## Defect

`ceph health mute <code> <ttl>` must refuse a duration that it cannot parse
with `EINVAL`. In the affected versions such a duration aborts the leading
monitor (Ceph Tracker 58003).

`parse_timespan` in `src/common/ceph_time.cc` throws `std::invalid_argument`
for an unknown unit, a missing number and a number out of range.
`HealthMonitor::prepare_command` in
[v17.2.7 HealthMonitor.cc](https://github.com/ceph/ceph/blob/v17.2.7/src/mon/HealthMonitor.cc)
calls it without a handler, so the exception ends the process.
[v17.2.8](https://github.com/ceph/ceph/blob/v17.2.8/src/mon/HealthMonitor.cc)
catches it and answers with `EINVAL`.

A client that loses its monitor sends the command again. The next leader then
aborts in the same way, so one command can cost the cluster its quorum.

The command came with the defect in Octopus 15.2.0, so no version is from before
it. Quincy is corrected in 17.2.8, and Reef has the correction from 18.2.0.
[experiment.json](experiment.json) lists the comparison set.

## Procedure

```sh
./experiment run mon/health_mute_bad_ttl_abort
```

Each image supplies three monitors, a manager and one OSD.

1. All three monitors must be in quorum.
2. As the control, `ceph health mute OSD_DOWN 1h --sticky` must succeed, and
   `ceph health detail` must list the mute. The mute is sticky because no OSD is
   down. The monitor parses the duration before it looks for the alert, so this
   does not change the path to the defect.
3. The trigger is the same command with the duration `1zz`. It gets 45 seconds
   for an answer.
4. The test then reads the state and the log of each monitor container and, from
   the running ones, the quorum.

## Result

- `REPRODUCED`: the monitor that led the quorum ended, its log names an uncaught
  `std::invalid_argument` followed by the abort, and the command got no answer.
  The other monitors may have aborted too.
- `NOT_REPRODUCED`: the command failed with `EINVAL` and named the invalid
  duration, and all three monitors are running and in quorum.
- A monitor that ended for another reason, an abort without the leader, a lost
  quorum without an abort and any other answer fail the run.

## Not covered

Other malformed durations and other commands that parse a duration. The test
does not restart the aborted monitors.
