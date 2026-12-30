# Crash at the end of fs down

## Defect

`ceph fs set <name> down true` stops all ranks of a filesystem. At the end, rank 0 has
moved everything out of its journal and writes one last event. If the MDS then dies, the
next one finds a journal without any subtree. The affected versions take this for damage.
They mark the rank as damaged, and nobody can use the filesystem (Ceph Tracker 72983).

`MDSRank::rejoin_done` in
[v19.2.6 MDSRank.cc](https://github.com/ceph/ceph/blob/v19.2.6/src/mds/MDSRank.cc) calls
`damaged` whenever rank 0 has no subtree.
[v19.2.7](https://github.com/ceph/ceph/blob/v19.2.7/src/mds/MDSRank.cc) does so only if the
journal has more than one event.

Squid is corrected in 19.2.7 and Tentacle in 20.2.1.
[experiment.json](experiment.json) lists the comparison set.

## Procedure

```sh
./experiment run cephfs/rank0_damaged_after_interrupted_stop
```

One cluster with one OSD and one filesystem, which has one active MDS and a standby. The
test writes three files.

1. As the control, the test sets the filesystem down and up again. It must read the files.
2. The option `mds_kill_shutdown_at` with the value 10 ends the active MDS after its last
   event in the journal.
3. The trigger is `down true`. The active MDS must die with the assertion of this option,
   and the standby takes over.
4. If the rank stops, the test sets the filesystem up again and reads the files.

## Result

- `REPRODUCED`: rank 0 is damaged, and the MDS that took over has logged
  `No subtrees found for root MDS rank!`.
- `NOT_REPRODUCED`: the standby stops the rank, and the files can be read afterwards.
- Any other state, and damage for another reason, fail the run.

## Not covered

The repair of the damaged rank, and a crash at another point of the stop.
