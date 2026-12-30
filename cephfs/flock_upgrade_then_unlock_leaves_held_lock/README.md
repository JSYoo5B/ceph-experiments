# Unlock during the upgrade of a flock

## Defect

A client that has a shared lock on a file can ask for an exclusive one and wait for it.
The MDS then has a held lock and a waiting request of the same owner. If this owner
unlocks the file, the affected versions only remove the waiting request (Ceph Tracker
79952). The shared lock stays, although nobody owns it any more, and no other client gets
an exclusive lock.

`Server::handle_client_file_setlock` in
[v19.2.8 Server.cc](https://github.com/ceph/ceph/blob/v19.2.8/src/mds/Server.cc) removes either the waiting request or the lock.
[v19.2.9](https://github.com/ceph/ceph/blob/v19.2.9/src/mds/Server.cc) removes both.

Squid is corrected in 19.2.9. Quincy, Reef, Tentacle up to 20.2.6 and Umbrella up to
21.2.2 have no correction.
[experiment.json](experiment.json) lists the comparison set.

## Procedure

```sh
./experiment run cephfs/flock_upgrade_then_unlock_leaves_held_lock
```

One cluster with one OSD and a filesystem. A program has two libcephfs clients, A and B,
and gives the owner of each lock itself.

1. As the control, both clients take a shared lock on a file and unlock it. B must then
   get an exclusive lock.
2. On another file both take a shared lock, and a thread of A asks for an exclusive one.
   It must still wait after five seconds.
3. The trigger is an unlock of A for the same owner. The waiting call must end with
   `EINTR`.
4. B unlocks too, and then asks for an exclusive lock for 30 seconds.

## Result

- `REPRODUCED`: B does not get the exclusive lock.
- `NOT_REPRODUCED`: B gets the exclusive lock.
- Any other combination fails the run.

## Not covered

Locks of `fcntl`, which the same code handles, and the kernel client.
