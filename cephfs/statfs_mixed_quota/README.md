# statfs below a byte quota and a nearer file quota

## Defect

Tentacle 20.2.1 through 20.2.4 use one quota root in `Client::_statfs`.
A child with only a file quota hides its parent's byte quota and statfs
reports the data pool capacity. Tentacle 20.2.5 looks up each quota
separately. Squid already includes both lookups when path-based statfs
appears in 19.2.4, so 19.2.5 contains the correction. Compare
`src/client/Client.cc` at v19.2.3, v19.2.4, v19.2.5, v20.2.4 and v20.2.5.
This checks reported capacity only. It does not exercise enforcement.

## Procedure

Run `./experiment run cephfs/statfs_mixed_quota` on Linux
with Docker and a data pool larger than 64 MiB. The image supplies Python
libcephfs. Each case has a parent with a directory in it, one 4 MiB file in
each and its own quotas: a byte quota of 64 MiB on the directory or on the
parent, with or without a limit of 100 files on the directory. The cases use
one cluster, because none of them changes it for the others.

A fresh mount with quota accounting and quota reporting enabled reads the
inodes, quota attributes, recursive byte counts and capacities. The directory
above the parent has no quota and gives the capacity of the pool.

## Result

Without a file quota below the byte quota of the parent, the directory must
report the capacity and free space of the byte quota, and so must the parent in
every case. With one, the capacity of the pool means `REPRODUCED`, and the quota
and free space of the parent mean `NOT_REPRODUCED`. Other differences fail the
test.
