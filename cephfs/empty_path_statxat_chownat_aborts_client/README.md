# Calls of libcephfs with an empty path

## Defect

`ceph_statxat` and `ceph_chownat` of libcephfs take an open directory and a path
below it. An empty path is a normal input: with the flag `AT_EMPTY_PATH` it means
the directory itself, like in `fstatat` and `fchownat` of Linux, and without it
the call can return an error. In the affected versions it aborts the process of
the client (Ceph Tracker 68189).

Both calls make a `filepath` from the path. `filepath::set_path` in
[v19.2.2 filepath.h](https://github.com/ceph/ceph/blob/v19.2.2/src/include/filepath.h)
reads the first character of a string view without a test for an empty one, and
the release builds check this access. In
[v18.2.8 Client.cc](https://github.com/ceph/ceph/blob/v18.2.8/src/client/Client.cc)
the calls handle an empty path first, and
[v19.2.3 filepath.h](https://github.com/ceph/ceph/blob/v19.2.3/src/include/filepath.h)
tests for one.

Quincy has no correction. Reef is corrected in 18.2.8 and Squid in 19.2.3, and
Tentacle has the correction from 20.2.0. [experiment.json](experiment.json) lists
the comparison set.

## Procedure

```sh
./experiment run cephfs/empty_path_statxat_chownat_aborts_client
```

Each case has a cluster of its own with two OSDs and one filesystem with one MDS, and a
directory with one file. [call_at_open_directory.py](call_at_open_directory.py) uses the C
interface of libcephfs. Each call runs in a process of its own, which mounts the
filesystem and opens the directory.

1. As the control, both calls must succeed with the name of the file. `ceph_statxat` must
   read the owner `root`, and `ceph_chownat` must change it.
2. The triggers are the same calls with an empty path. `ceph_chownat` gets
   `AT_EMPTY_PATH`. `ceph_statxat` does not, because it refuses this flag in the
   affected versions before it looks at the path.

## Result

- `REPRODUCED`: `SIGABRT` ended the process of both calls with an empty path.
- `NOT_REPRODUCED`: both calls returned success or an error. After a success of
  `ceph_chownat` the directory has the new owner, and one of `ceph_statxat` read the
  owner `root`.
- Any other signal, only one aborted call and a control that fails end the run
  with an error.

## Not covered

The other calls of libcephfs that take an open directory and a path, and whether
the fixed versions support `AT_EMPTY_PATH` in `ceph_statxat`.
