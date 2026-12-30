# Configuration target with trailing spaces

## Defect

`ceph config set` stores an option for a target, such as the name of a daemon. The
affected monitors keep spaces behind the name. The option then belongs to a target that no
daemon has, so that it has no effect. A removal with the right name does not delete it
(Ceph Tracker 77598).

The handling of `config set` in
[v20.2.2 ConfigMonitor.cc](https://github.com/ceph/ceph/blob/v20.2.2/src/mon/ConfigMonitor.cc) takes the target as it is.
[v20.2.3](https://github.com/ceph/ceph/blob/v20.2.3/src/mon/ConfigMonitor.cc) removes the spaces first.

Tentacle is corrected in 20.2.3, and Umbrella has the correction from 21.2.0. Quincy
17.2.8, Reef 18.2.8 and Squid 19.2.9 have no correction.
[experiment.json](experiment.json) lists the comparison set.

## Procedure

```sh
./experiment run mon/config_target_whitespace_not_trimmed
```

One cluster with one monitor and one OSD.

1. As the control, `debug_ms` for `osd.0` must reach the OSD. After its removal the OSD
   must have the default again, and the option must be gone from `ceph config dump`.
2. The trigger is the same option for the name with two spaces behind it. The test sets a
   second option for the right name and waits until the OSD has it. By then the OSD has
   the configuration after the trigger too.
3. The test reads `debug_ms` from the OSD, removes the option for `osd.0` and reads the
   database before and after the removal.

## Result

- `REPRODUCED`: the OSD has the default value. The option is stored for the name with the
  spaces, before and after the removal.
- `NOT_REPRODUCED`: the OSD has the new value, the option is stored for `osd.0`, and it is
  gone after the removal.
- Any other combination fails the run.

## Not covered

Spaces before the name, and other commands with a target.
