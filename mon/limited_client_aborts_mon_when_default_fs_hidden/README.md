# Command about a rank from a client of one filesystem

## Defect

A client can be limited to one filesystem. The monitor hides the other filesystems from its
commands. If one of these is the default filesystem, a command that names an MDS only by its
rank ends the monitor (Ceph Tracker 83984). The client then sends the command to the next
monitor, which ends too, until the cluster has no quorum. The client needs no right to change
anything for this.

`FSMap::filter` in
[v21.2.2 FSMap.h](https://github.com/ceph/ceph/blob/v21.2.2/src/mds/FSMap.h) removes the hidden
filesystems and keeps the number of the default one. `FSMap::parse_role` in
[FSMap.cc](https://github.com/ceph/ceph/blob/v21.2.2/src/mds/FSMap.cc) then looks for this
number without a check.

All releases from Quincy to Umbrella have the defect, and none has a correction.
[experiment.json](experiment.json) lists the comparison set.

## Procedure

```sh
./experiment run mon/limited_client_aborts_mon_when_default_fs_hidden
```

One cluster with three monitors and the filesystems `tc-a` and `tc-b`, and a client that
`ceph fs authorize` limits to `tc-b`. Only `tc-b` has an MDS. The command is
`ceph mds metadata 0`.

1. As the first control, the client sends the command while `tc-b` is the default filesystem.
   The answer is the metadata of the MDS.
2. As the second control, the administrator sends it while `tc-a` is. The answer is an error,
   because `tc-a` has no MDS.
3. The trigger is the command from the client while `tc-a` is the default filesystem.

## Result

- `REPRODUCED`: at least one monitor ends with the exception `std::out_of_range`, and the
  command has no answer after 45 seconds.
- `NOT_REPRODUCED`: all monitors run, and the command fails.

A monitor that ends for another reason fails the run.

## Not covered

Other commands that take a rank, and the return of the monitors after the abort.
