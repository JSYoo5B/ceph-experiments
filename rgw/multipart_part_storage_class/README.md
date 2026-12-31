# Reading numbered parts from a separate storage pool

## Defect

A multipart object's tail placement can differ from the bucket placement.
The numbered read needs the part head. In `src/rgw/driver/rados/rgw_rados.cc`
at v21.2.2, `get_part_obj_state` requests its state using the bucket's
placement. The object can appear absent in that pool even though the
manifest lets RGW read the whole object. At v22.0.0 the lookup uses the
tail placement with a fallback for older objects. This source comparison
does not establish a runtime result for v22.0.0.

[experiment.json](experiment.json) covers Reef, Squid, Tentacle and Umbrella.
Reef 18.2.7 lacks the numbered GET handler present in 18.2.8
(`src/rgw/rgw_rest_s3.cc`). A server that ignores the part number cannot
provide an unaffected control.

## Procedure

Run `./experiment run rgw/multipart_part_storage_class` from
the repository root on a Docker host. Each image gets its own cluster.
Cleanup purges the buckets and discards the cluster with its extra pool.

The gateway starts with COLD on its own pool, and the test verifies the zone
mapping. Each case has a bucket of its own and uploads the same two
distinguishable parts (5 MiB and 64 KiB), to STANDARD as the control and to
COLD. It checks the tail placement in the manifest, the whole-object HEAD class
and length, and the entire GET body.

The test then reads each part with GET and HEAD. Both STANDARD parts must return
200 or 206 with the correct length, a part count of two and exact GET bytes. In
both cases GET of part 3, which does not exist, must return 400 `InvalidPart`.

## Result

* `REPRODUCED` requires both COLD parts to return GET 400 `InvalidPart` and
  HEAD 400. HEAD has no error body.
* `NOT_REPRODUCED` requires both COLD parts to pass the STANDARD checks.
* Unrelated errors, inconsistent results of GET and HEAD or of the two parts,
  missing metadata on a successful read or failed controls invalidate the run.

## Not covered

This tests fresh two-part uploads. It does not trace pool I/O or exercise
legacy layouts, range requests or lifecycle transitions.
