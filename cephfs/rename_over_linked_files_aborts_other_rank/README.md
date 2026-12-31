# Two renames over names of one file with two MDS ranks

## Defect

A file has two names, and a client renames other files over both of them. The rename over
the first name returns to the client before it is in the journal of its MDS. Another MDS that
takes part in the second rename asks for the file and gets the first name with its old
content. When the first rename is in the journal, the owner sends the new content of the name.
The other MDS expects an empty name and aborts (Ceph Tracker 81730).

The first name is locked until its rename is complete. `MDCache::handle_discover` in
[v21.2.0 MDCache.cc](https://github.com/ceph/ceph/blob/v21.2.0/src/mds/MDCache.cc) gives out
a locked name to a request that asks for it.
[v21.2.1](https://github.com/ceph/ceph/blob/v21.2.1/src/mds/MDCache.cc) does so only as long
as no change of the name is pending.

Quincy, Reef, Squid and Tentacle have the defect, and no release with the correction. Umbrella
has the correction from 21.2.1. [experiment.json](experiment.json) lists the comparison set.

## Procedure

```sh
./experiment run cephfs/rename_over_linked_files_aborts_other_rank
```

Each case has a filesystem with two active MDSs and a standby. Rank 1 has the directories
`/d/A` and `/d/B`, and rank 0 has `/d/C`. The file `/d/A/f` has the second name `/d/B/f-link`,
and `/d/C/u` has the second name `/d/B/u-link`. One client renames `/d/A/t` over `/d/A/f`, and
then `/d/B/u-link` over `/d/B/f-link`. Rank 0 takes part in the second rename, because it has
the file `u`.

1. As the control, the client waits after the first rename until it is in the journal. Both
   renames must succeed.
2. The trigger is the second rename directly after the first. The option `mds_log_pause`
   holds the journal of rank 1 back for five seconds, so that the order is always the same.
   An affected MDS also aborts without it, because it writes its journal with a delay.

## Result

- `REPRODUCED`: the MDS of rank 0 aborts at `dnl->is_null()` in `MDCache::handle_dentry_link`.
- `NOT_REPRODUCED`: the second rename waits for the first one, no MDS ends, and both names
  have their new files.

Any other abort fails the run.

## Not covered

The kernel client, and the standby that takes rank 0 after the abort.
