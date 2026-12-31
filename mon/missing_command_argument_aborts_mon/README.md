# Monitor commands without a required argument

## Defect

The `ceph` command checks that a command has all required arguments. A client that uses
librados can send any command. If a required argument is missing, some handlers of the monitor
write an error text and read the missing argument for it. This ends the monitor
(Ceph Tracker 84565). The client then sends the command to the next monitor, which ends too,
until the cluster has no quorum.

`OSDMonitor::parse_pgid` and `OSDMonitor::prepare_command_impl` in
[v21.2.2 OSDMonitor.cc](https://github.com/ceph/ceph/blob/v21.2.2/src/mon/OSDMonitor.cc) call
`cmdmap.at` after `cmd_getval` did not find the argument.

The experiment has four commands, each with a result of its own:

| Name | Command | Missing argument |
| --- | --- | --- |
| `pg-map` | `pg map` | `pgid` |
| `setmaxosd` | `osd setmaxosd` | `newmax` |
| `set-full-ratio` | `osd set-full-ratio` | `ratio` |
| `reweight` | `osd reweight` | `weight` |

A client needs only the right to read from the monitors for `pg map`. This command has the
defect from Reef on, and Quincy refuses it with an error. The other three have the defect in all
releases from Quincy to Umbrella. No release has a correction.
[experiment.json](experiment.json) lists the comparison set.

## Procedure

```sh
./experiment run mon/missing_command_argument_aborts_mon
```

Each command has a cluster of its own with three monitors. The client of `pg map` has the
capability `allow r` on the monitors, and the administrator sends the others.

1. As the control, the client sends the command with all arguments. It must succeed.
2. The trigger is the same command without one argument.

## Result

- `REPRODUCED`: at least one monitor ends with the exception `std::out_of_range`, and the
  command has no answer after 45 seconds.
- `NOT_REPRODUCED`: all monitors run, and the command fails with `EINVAL` and names the
  argument.

A monitor that ends for another reason fails the run.

## Not covered

Other commands with the same code, and the return of the monitors after the abort.
