# Listing of a split directory

## Defect

The MDS splits a large directory into fragments. Each has the names whose hash is in one
range. A client reads them one after another and keeps its position either as a fragment
or as a hash. While all fragments so far are empty, the affected versions keep it as a
fragment, although the names that they receive have positions with a hash. If the hash of
the first name is exactly the start of its fragment, the listing skips this name without
an error (Ceph Tracker 79517).

`Client::_readdir_r_cb` in
[v19.2.8 Client.cc](https://github.com/ceph/ceph/blob/v19.2.8/src/client/Client.cc)
searches the received names for the first one that is not before the position. The
comparison treats a fragment as greater than a hash of the same value.
[v19.2.9](https://github.com/ceph/ceph/blob/v19.2.9/src/client/Client.cc) changes the
position to a hash in `Client::insert_readdir_results`.

Squid is corrected in 19.2.9. Quincy, Reef, Tentacle up to 20.2.6 and Umbrella up to
21.2.2 have no correction.
[experiment.json](experiment.json) lists the comparison set.

## Procedure

```sh
./experiment run cephfs/readdir_skips_name_at_fragment_boundary
```

One cluster with one OSD and a filesystem with one MDS. A directory gets 21 files. The
hash of `f3334831` is `0x800000`, the middle of all hashes, and the hashes of the others
are greater. The first half of the fragments is therefore empty, and one fragment starts
at this name.

1. As the control, a new libcephfs client lists a snapshot of the directory, and then the
   directory itself, while it has one fragment. Both must have all names.
2. The test sets `mds_bal_split_size` to 3 and `mds_bal_merge_size` to 0, and creates a
   second directory with the same names. The MDS must report a fragment that starts at
   `0x800000`.
3. The trigger is the same listing of the second directory with a new client.

## Result

- `REPRODUCED`: both listings lack only `f3334831`.
- `NOT_REPRODUCED`: both listings have all names once.
- Any other combination fails the run.

## Not covered

The listing of the differences between two snapshots, which uses the same position, and
the kernel client.
