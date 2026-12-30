# Full sync of a bucket whose keys have a percent sign

## Defect

A zone that begins to replicate a bucket lists it in the other zone page by page. In
the affected versions this stops if the last key of a page has a percent sign
(Ceph Tracker 71998). The objects after this page are never replicated.

The request for the next page has this key as a parameter.
`RGWRESTGenerateHTTPHeaders::init` in
[v19.2.8 rgw_rest_client.cc](https://github.com/ceph/ceph/blob/v19.2.8/src/rgw/rgw_rest_client.cc)
signs the parameters without encoding them. The signature then does not match the
request, and the other zone refuses it.
[v19.2.9](https://github.com/ceph/ceph/blob/v19.2.9/src/rgw/rgw_rest_client.cc)
encodes them first.

Quincy and Reef have no correction. Squid is corrected in 19.2.9, and Tentacle has
the correction from its first release. [experiment.json](experiment.json) lists the
comparison set.

## Procedure

```sh
./experiment run rgw/full_sync_percent_key_stuck
```

Two clusters with one OSD and one gateway each are the zones `first` and `second`
of one zonegroup. A page has 1000 names. From the source, a zone lists each index
shard by itself in Quincy, and the whole bucket in the later releases. Each bucket has one
index shard, so that all versions have the same end of a page.

1. The test creates two buckets, turns their synchronization off and stores 1500
   objects in each. The keys are `obj-0000` to `obj-1499` in one bucket and
   `obj%-0000` to `obj%-1499` in the other. The second zone must have none of them.
2. As the control, the synchronization of the bucket without percent signs is turned
   on. All objects must arrive in the second zone.
3. The trigger is the same for the other bucket. The test waits until all objects
   have arrived or no more came for two minutes.

## Result

- `REPRODUCED`: 1000 objects arrived.
- `NOT_REPRODUCED`: all 1500 objects arrived.
- Any other number and missing objects of the control fail the run.

## Not covered

Other characters that have to be encoded, and the replication of single changes.
