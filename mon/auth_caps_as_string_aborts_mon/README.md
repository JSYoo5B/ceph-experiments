# Auth command with its caps in one string

## Defect

The `caps` argument of `auth add` is a list of strings. A monitor must refuse a
command that gives it as one string with `EINVAL`. In the affected versions the
monitor that receives such a command aborts (Ceph Tracker 54558).

`Monitor::_generate_command_map` in `src/mon/Monitor.cc` reads the caps as a
list, and `cmd_getval` throws `bad_cmd_get` for another type.
`Monitor::handle_command` in
[v17.2.3 Monitor.cc](https://github.com/ceph/ceph/blob/v17.2.3/src/mon/Monitor.cc)
calls it without a handler, so the exception ends the process.
[v17.2.4](https://github.com/ceph/ceph/blob/v17.2.4/src/mon/Monitor.cc) catches
it and answers with `EINVAL`.

The monitor does this before it checks the permissions of the client. A client
that loses its monitor sends the command again to the next one, which then
aborts in the same way, so one command can cost the cluster its quorum.

Quincy has the defect from 17.2.0 to 17.2.3, and Reef has the correction from
18.2.0. [experiment.json](experiment.json) lists the comparison set.

## Procedure

```sh
./experiment run mon/auth_caps_as_string_aborts_mon
```

Each image supplies three monitors, a manager and one OSD.

1. All three monitors must be in quorum.
2. As the control, `auth add` with the caps `["mon", "allow r"]` must create an
   entity with these caps.
3. The trigger is the same command for another entity with the caps
   `"mon 'allow r'"`. Both go through the Python binding of librados, because
   the `ceph` command always sends a list. The command gets 45 seconds for an
   answer.
4. The test then reads the state and the log of each monitor container and, from
   the running ones, the quorum.

## Result

- `REPRODUCED`: at least one monitor ended, its log names an uncaught
  `ceph::common::bad_cmd_get` followed by the abort, and the command got no
  answer.
- `NOT_REPRODUCED`: the command failed with `EINVAL` and named the caps, and all
  three monitors are running and in quorum.
- A monitor that ended for another reason, an answer despite an abort, a lost
  quorum without an abort and any other answer fail the run.

## Not covered

The RESTful module of the manager, through which the defect was reported, and
commands sent with `ceph tell` to one monitor, which take another path. The test
does not restart the aborted monitors.
