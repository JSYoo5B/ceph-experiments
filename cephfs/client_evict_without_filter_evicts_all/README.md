# Eviction of CephFS clients without a filter

## Defect

`ceph tell mds.<filesystem>:<rank> client evict` ends the sessions of the clients
that match its filters, such as `id=4305`, and puts their addresses on the
blocklist. In the affected versions the filters are optional, and a command
without one matches every client (Ceph Tracker 58619). Somebody who only wants to
see how the command works cuts off all clients of the rank.

The registration of the command in
[v18.2.4 MDSDaemon.cc](https://github.com/ceph/ceph/blob/v18.2.4/src/mds/MDSDaemon.cc)
does not require `filters`. In
[v18.2.5](https://github.com/ceph/ceph/blob/v18.2.5/src/mds/MDSDaemon.cc) it does,
so the command is refused before it reaches the sessions.

Quincy is corrected in 17.2.8, Reef in 18.2.5 and Squid in 19.2.1.
[experiment.json](experiment.json) lists the comparison set.

## Procedure

```sh
./experiment run cephfs/client_evict_without_filter_evicts_all
```

Each case has a cluster of its own with two OSDs and one filesystem with one MDS.
[write_around_eviction.py](write_around_eviction.py) mounts the filesystem with three
libcephfs clients and sends one command. Before and after it the program reads for every
client whether the MDS has its session and whether its address is on the blocklist, and
lets it make a new file with data within 20 seconds.

1. As the control, `client evict` with the ID of the third client must evict only this
   one.
2. The trigger is `client evict` without a filter.

## Result

- `REPRODUCED`: the command without a filter succeeded. The MDS has no session of the
  clients, all are on the blocklist, and none can make a file.
- `NOT_REPRODUCED`: this command was refused with the exit code 22 (`EINVAL`) because it
  has no filter, and all clients still work.
- Any other combination fails the run, such as a client that does not work before the
  command or a command that fails with another exit code.

## Not covered

`session evict`, which is another name of the same command, and clients of the
kernel.
