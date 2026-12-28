# RGW numbered reads of a multipart object that has one part

## Defect

An application that uploads every object above a size threshold in parts
creates multipart objects with exactly one part. `GET ?partNumber=1` on such
an object must return the part with its length and a part count of 1
(`x-amz-mp-parts-count`). In Squid 19.1.0, a release candidate, the request
is never answered (Ceph Tracker 66705).

### Mechanism

`get_part_obj_state` in
[v19.1.0 rgw_rados.cc](https://github.com/ceph/ceph/blob/v19.1.0/src/rgw/driver/rados/rgw_rados.cc)
takes the part ID at the end of the manifest for one more than the part
count. For a single part that ID is 1, so the count becomes 0. The function
then copies stripes until the part ID changes. No later part exists, so the
loop has no end.
[v19.1.1](https://github.com/ceph/ceph/blob/v19.1.1/src/rgw/driver/rados/rgw_rados.cc)
keeps the count at 1 or more and stops at the end of the manifest.

This is an explanation from the source. The test takes no call trace and its
symptom names no cause.

[experiment.json](experiment.json) lists the comparison set. Reef first reads by
part number in 18.2.8, which already has the correction.

## Procedure

```sh
go run ./cmd/experiment run rgw/single_part_multipart_read
```

Each image supplies a cluster with one OSD and one gateway. The image must
have `getconf`, and process 1 of the gateway container must be `radosgw`. An
affected image takes about two minutes longer, because unanswered reads wait
out their 30-second deadline and the gateway is inspected afterwards.

### Trigger and controls

| Object | Parts | Role |
| --- | --- | --- |
| `single-small` | 64 KiB, one stripe | trigger |
| `single-large` | 9 MiB, three stripes | trigger |
| `two-parts` | 5 MiB and 64 KiB | control |

1. Each object has a multipart ETag with the right count, a manifest that
   starts at part 1 and a whole GET with the exact bytes.
2. GET and HEAD of both parts of `two-parts` return the part's length, a part
   count of 2 and, for GET, the exact bytes. GET of part 3 returns
   400 `InvalidPart`. If this fails, the single-part objects are not read.
3. GET and then HEAD of part 1 of each single-part object is the trigger. It
   must return the length, a part count of 1 and, for GET, the exact bytes.
4. After each answered read the same gateway process must still return the
   whole object. GET of part 2 must return 400 `InvalidPart`.

After a read that does not end, the remaining reads of that object are not
sent, because the request may still hold a gateway thread. HEAD is therefore
not tested on an image whose GET is unanswered.

## Result

- `REPRODUCED`: a read of part 1 was written to the gateway and did not end
  within its deadline while the same gateway process kept running, or it was
  answered with another status, length, body or part count. The symptoms say
  which.
- `NOT_REPRODUCED`: every read of part 1 returned the part.
- A failed condition or control, a request that never reached the gateway, a
  transport error and a restarted or unreadable gateway fail the run.

The process-wide CPU time in a symptom includes earlier unanswered reads of
the same run.

## Not covered

Ranges combined with a part number, versioned buckets, encrypted or
compressed objects, copies and other storage classes.
