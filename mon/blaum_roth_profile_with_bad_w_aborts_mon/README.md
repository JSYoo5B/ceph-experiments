# Erasure code profile with a w that is not a number

## Defect

An erasure code profile for the technique `blaum_roth` can have the word size `w`. Umbrella
checks this value when a client creates the profile. If the value is not a number, the leader
of the monitors aborts (Ceph Tracker 84565). The client then sends the command to the next
leader, which aborts too. The cluster has no quorum any more until an administrator starts the
monitors again.

`OSDMonitor::prepare_command_impl` in
[v21.2.2 OSDMonitor.cc](https://github.com/ceph/ceph/blob/v21.2.2/src/mon/OSDMonitor.cc)
converts the value with `std::stoi` and does not catch the exception.

The check arrived with Umbrella 21.2.0. All its releases have the defect, and none has a
correction. [experiment.json](experiment.json) lists the comparison set.

## Procedure

```sh
./experiment run mon/blaum_roth_profile_with_bad_w_aborts_mon
```

One cluster with three monitors. The test creates two profiles with
`ceph osd erasure-code-profile set`, the plugin `jerasure` and the technique `blaum_roth`.

1. As the control, a profile has `w=6`.
2. The trigger is a profile with `w=x`.

## Result

- `REPRODUCED`: at least one monitor ends with the exception `std::invalid_argument`, and the
  command has no answer after 45 seconds.
- `NOT_REPRODUCED`: all monitors run, and the command has an answer. This can be an error.

A monitor that ends for another reason fails the run.

## Not covered

The upgrade of a cluster that already has such a profile. The health check of Umbrella converts
the value in the same way, but 20.2.6 refuses this profile when a client creates it.
