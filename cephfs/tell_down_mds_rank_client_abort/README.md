# Command to an MDS rank that is down

## Defect

`ceph tell mds.<filesystem>:<rank>` sends a command to the MDS that holds a rank
of a filesystem. If no MDS holds the rank, the command must report this. In the
affected versions it aborts (Ceph Tracker 61844). The library of the client does
so, and therefore also other programs that use it, such as the dashboard in
ceph-mgr.

`Client::resolve_mds` in
[v18.2.4 Client.cc](https://github.com/ceph/ceph/blob/v18.2.4/src/client/Client.cc)
looks up the MDS of the rank with a function that throws an exception for a rank
that is down, and nothing catches it.
[v18.2.5](https://github.com/ceph/ceph/blob/v18.2.5/src/client/Client.cc) tests
the rank first and returns `EAGAIN`.

Quincy has no correction. Reef is corrected in 18.2.5 and Squid in 19.2.1, and
Tentacle has the correction from 20.2.0. [experiment.json](experiment.json) lists
the comparison set.

## Procedure

```sh
./experiment run cephfs/tell_down_mds_rank_client_abort
```

One cluster with two OSDs and one filesystem with one MDS and no standby.

1. As a control, `ceph tell mds.<filesystem>:0 session ls` must print the
   sessions.
2. `ceph fs fail` takes rank 0 from the MDS, and the filesystem must report the
   rank as failed. A stopped MDS alone can keep its rank in the map.
3. The trigger is the same `ceph tell` command.

## Result

- `REPRODUCED`: `SIGABRT` ended the command, and its output has the exception
  `std::out_of_range`.
- `NOT_REPRODUCED`: the command reported `Error EAGAIN`, the error for a rank that is
  down, and exited with 11.
- A success, any other error, a command that does not end in a minute and any other
  signal fail the run.

## Not covered

The dashboard, whose list of clients takes the same way and then ends ceph-mgr.
