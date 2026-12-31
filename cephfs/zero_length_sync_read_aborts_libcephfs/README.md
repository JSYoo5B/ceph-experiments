# Zero-length read with O_SYNC

## Defect

A read through a handle with `O_SYNC` first flushes the part of the file that it
reads. If the read has the length zero and the client has unflushed data of the
file, the affected versions of libcephfs abort the process (Ceph Tracker 73037).

`Client::_flush_range` in
[v20.2.6 Client.cc](https://github.com/ceph/ceph/blob/v20.2.6/src/client/Client.cc)
passes the length on to the object cacher. This maps the range to objects with
`Striper::file_to_extents`, which asserts that there is a length.
[v21.2.0](https://github.com/ceph/ceph/blob/v21.2.0/src/client/Client.cc) returns
before that.

Quincy, Reef, Squid and Tentacle have no correction. Umbrella has it from 21.2.0.
[experiment.json](experiment.json) lists the comparison set.

## Procedure

```sh
./experiment run cephfs/zero_length_sync_read_aborts_libcephfs
```

One cluster with one OSD and one filesystem. A program opens a file twice, for
writing without `O_SYNC` and for reading. It writes 4 MiB and at once reads through
the other handle. Between both it asks the admin socket of its own client whether the
client has unflushed data of the file, and a run without this fails.

- As controls, a read of one byte with `O_SYNC` must return it, and a read of zero
  bytes without `O_SYNC` must return nothing.
- The trigger is a read of zero bytes with `O_SYNC`.

Each case has a process and a file of its own on the same cluster.

## Result

- `REPRODUCED`: the process aborted with the failed assertion `len > 0`.
- `NOT_REPRODUCED`: the read returned zero bytes, and the process ended normally.
- Any other end of the process fails the run.

## Not covered

A non-blocking request of zero bytes with fsync, which the tracker describes.
