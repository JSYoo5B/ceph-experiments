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

Run `go run ./cmd/experiment run cephfs/statfs_mixed_quota` on Linux
with Docker and a data pool larger than 64 MiB. The image supplies Python
libcephfs. A fresh mount with quota accounting and quota reporting enabled
checks distinct inodes, quota attributes and recursive byte counts after
writing one 4 MiB file per directory. The parent has a 64 MiB limit.
One child has a 100-file limit and the other has none. Separate directories
exercise a byte quota alone, both quotas together and the pool capacity.

## Result

The parent, plain child and independent quota controls must report the
expected capacity and free space. Pool capacity at the file-limited child
means `REPRODUCED`. Its parent's quota and free space mean
`NOT_REPRODUCED`. Other differences fail the test.
