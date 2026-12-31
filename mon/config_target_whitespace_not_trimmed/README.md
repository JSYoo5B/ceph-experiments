# Configuration target with trailing spaces

## Defect

`ceph config set` stores an option for a target, such as the name of a daemon. The
affected monitors keep spaces behind the name. The option then belongs to a target that no
daemon has, so that it has no effect. A removal with the right name does not delete it
(Ceph Tracker 77598).

`config set` and `config rm` pass the target to `ConfigMap::parse_mask`. In
[v20.2.2 ConfigMap.cc](https://github.com/ceph/ceph/blob/v20.2.2/src/mon/ConfigMap.cc) this function takes the target as it is.
[v20.2.3](https://github.com/ceph/ceph/blob/v20.2.3/src/mon/ConfigMap.cc) removes the spaces around each part of it.

Tentacle is corrected in 20.2.3, and Umbrella has the correction from 21.2.0. Quincy
17.2.8, Reef 18.2.8 and Squid 19.2.9 have no correction.
[experiment.json](experiment.json) lists the comparison set.

## Procedure

```sh
./experiment run mon/config_target_whitespace_not_trimmed
```

Each case has a cluster of its own with one monitor and one OSD, because an option that is
not removed would stay for the other case. At first the OSD has the default of `debug_ms`,
and `ceph config dump` does not have the option.

1. The test sets `debug_ms`. The control uses the name `osd.0`, and the trigger the same
   name with two spaces behind it.
2. The test sets a second option for the right name and waits until the OSD has it. By
   then the OSD has the configuration after step 1 too.
3. The test reads `debug_ms` from the OSD, removes the option for `osd.0` and reads the
   database before and after the removal.

In the control the OSD must have the new value, and the default again after the removal.
The option must be stored for `osd.0` and be gone after the removal.

## Result

- `REPRODUCED`: the OSD has the default value. The option is stored for the name with the
  spaces, before and after the removal.
- `NOT_REPRODUCED`: the OSD has the new value, the option is stored for `osd.0`, and it is
  gone after the removal.
- Any other combination fails the run.

## Not covered

Spaces before the name, and other commands with a target.
