# fsync under a write delegation

## Defect

An application can ask libcephfs for a write delegation, which lets it keep the
data of a file until another client needs it. NFS servers use this. In the affected
versions fsync of such a file never returns if the client runs without its object
cacher (Ceph Tracker 73298).

Without the object cacher `Client::_fsync` in
[v20.2.1 Client.cc](https://github.com/ceph/ceph/blob/v20.2.1/src/client/Client.cc)
waits until nothing refers to the capability to buffer writes. The delegation
itself holds such a reference as long as it lasts.
[v20.2.2](https://github.com/ceph/ceph/blob/v20.2.2/src/client/Client.cc) does not
count it. A client with the object cacher, which is the default, waits for the
cacher instead.

Quincy and Reef have no correction. Squid is corrected in 19.2.9 and Tentacle in
20.2.2. [experiment.json](experiment.json) lists the comparison set.

## Procedure

```sh
./experiment run cephfs/fsync_hangs_under_write_delegation
```

One cluster with one OSD and one filesystem. A program of the same version uses the
low-level API of libcephfs with `client_oc` set to `false`. It creates a file,
writes 4 KiB, calls `ceph_ll_fsync` and waits at most 30 seconds.

- In the control the program has no delegation, and fsync must succeed.
- In the other case it takes a write delegation before the write, which the client
  must grant.

Each case has a client and a file of its own on the same cluster.

## Result

- `REPRODUCED`: fsync did not return under the delegation.
- `NOT_REPRODUCED`: fsync succeeded.
- An error of fsync or of any other call fails the run.

## Not covered

A client with the object cacher, and a delegation that is recalled.
