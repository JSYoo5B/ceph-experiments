# Snapshot directory consistency across client cache eviction

## Defect

An open directory handle pins the inode. If its snapshot dentry is evicted,
rebuilding the path for the next readdir request can leave only the inode
number. The MDS then continues in the live directory at the requested
offset. See Ceph Tracker 82652 and v20.2.4 `src/client/Client.cc` and
`src/client/Inode.cc` for the readdir and path construction code.

The affected releases include Squid 19.2.8, Tentacle 20.2.6 and Umbrella
21.2.2. No corrected release is identified in these series.

## Procedure

Run `./experiment run cephfs/snapshot_readdir_eviction` on
Linux with Docker. The selected image needs Python libcephfs and client
debug logging. The cases share one cluster, because each has its own
directories and clients. Each case snapshots 3,000 files and replaces them with
3,000 disjoint live names. A new mount reads 50 names, looks up 2,000
other files, allows cache trimming and resumes on the same handle.
The control keeps the default cache size, and the other mount is limited to
100 cache entries. Logs must show multiple readdir requests in both cases and
eviction of the snapshot dentry between reads only on the limited mount.

## Result

The default-cache listing and both live listings must be exact. With an
intact snapshot prefix, live names in the continuation mean `REPRODUCED`.
An exact snapshot means `NOT_REPRODUCED`. Missing names alone or a failed
control cannot decide the defect.

## Not covered

This checks names, not file contents.
