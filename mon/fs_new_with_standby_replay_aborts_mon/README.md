# Creation of a filesystem that allows standby-replay

## Defect

`ceph fs new` can set options of the new filesystem in the same command. With
`allow_standby_replay` the leader of the monitors aborts (Ceph Tracker 80550). The client then
sends the command to the next leader, which aborts too. The cluster has no quorum any more
until an administrator starts the monitors again.

The command first makes the filesystem, then sets the options, and only then adds the
filesystem to the map. `FileSystemCommandHandler::set_val` in
[v21.2.2 FSCommands.cc](https://github.com/ceph/ceph/blob/v21.2.2/src/mon/FSCommands.cc)
changes most options in the new object, but looks for the filesystem in the map for this one.
By the source, `balance_automate` and a change of `refuse_standby_for_another_fs` do the same
and end the leader too. A correction must cover all three.

The options of `fs new` exist from Tentacle on. All releases of Tentacle and Umbrella have the
defect, and none has a correction. [experiment.json](experiment.json) lists the comparison
set.

## Procedure

```sh
./experiment run mon/fs_new_with_standby_replay_aborts_mon
```

One cluster with three monitors and four empty pools. No MDS runs, because the filesystems
need none.

1. As the first control, `ceph fs new` sets `max_mds` to 2.
2. As the second control, `ceph fs set` allows standby-replay for this filesystem.
3. The trigger is `ceph fs new` with `set allow_standby_replay true`.

## Result

- `REPRODUCED`: at least one monitor ends with the exception `std::out_of_range`, and the
  command has no answer after 45 seconds.
- `NOT_REPRODUCED`: all monitors run, and the new filesystem allows standby-replay.

A monitor that ends for another reason fails the run.

## Not covered

The options `balance_automate` and `refuse_standby_for_another_fs`, which the test does not run.
The return of the monitors after the abort, and an MDS in standby-replay.
