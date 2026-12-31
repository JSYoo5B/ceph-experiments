# Swift SLO HEAD reads every segment

## Defect

A client can use HEAD to learn the length of a Swift static large object
(SLO) without downloading it. RGW returns no body, but can still fetch the
entire payload from RADOS.

In [RGWGetObj::execute](https://github.com/ceph/ceph/blob/v21.2.2/src/rgw/rgw_op.cc#L2876),
manifest handling precedes the ordinary exit for a request without data.
The dynamic large object (DLO) handler stops after computing the length
when `get_data` is false. The SLO handler calls `iterate_slo_parts`, which
reaches `read_user_manifest_part` for each segment in the requested range.
A plain HEAD spans the whole object.

The SLO PUT and read paths appear together between v10.0.1 and v10.0.2
in `src/rgw/rgw_rest_swift.cc` and
[`src/rgw/rgw_op.cc`](https://github.com/ceph/ceph/blob/v10.0.2/src/rgw/rgw_op.cc#L979).
Earlier code cannot create the SLO required by this test. The same
unguarded iteration remains in Squid, Tentacle and Umbrella.
See [experiment.json](experiment.json) for the exact comparison and missing roles.

## Procedure

From the repository root, with Go 1.26 or later and an idle Linux Docker
engine, run one experiment at a time. The official Umbrella amd64 image
requires x86-64-v3.

```sh
./experiment run rgw/slo_head_segment_reads
```

`TestHead` starts one OSD, one RGW with Swift and S3, and an administrative
client from the selected image. It creates one user with a Swift subuser. All
cases use this cluster, which owns all data, including the window markers, and
is removed on cleanup.

### Trigger and controls

Each case stores the same 9 MiB in another layout, in buckets of its own. It
sends a full GET and then the plain HEAD.

| Case | Storage | Requests |
| --- | --- | --- |
| Control: S3 single PUT | One object | Signed GET and HEAD |
| Control: S3 multipart | 5 MiB and 4 MiB parts | Signed GET and HEAD |
| Control: Swift DLO | Prefix over three 3 MiB segments | Swift GET and HEAD |
| Trigger: Swift SLO | Explicit manifest over three separate 3 MiB segments | Swift GET and HEAD |

Check the Swift manifest headers and use bucket markers and the data pool
listing to identify the RADOS objects. Each GET must return the exact payload,
with at least the payload size returned by the OSD. For the DLO and the SLO it
must also show reads covering every segment. Each HEAD must return 200, the
payload length and no body. The three control HEADs must reach their own head or
manifest object and perform only metadata operations there. Idle windows before
the GET, between GET and HEAD and after HEAD must contain no other data pool
operation.

### Observing a request

The OSD keeps 20,000 historic operations for an hour. With
`debug_optracker=0/6` descriptions capture the requested extents and
class methods before execution. After each response the client creates a
unique marker in `default.rgw.buckets.data`. The test waits for that
operation in `dump_historic_ops` and examines new client request IDs in
the data pool since the previous marker, excluding the marker itself.

Only `stat`, `getxattrs` and `call version.read` count as metadata.
For `read offset~length`, clip the requested range to the segment end.
A zero length reads to the end. Coverage uses the union of ranges so
overlapping reads cannot hide a gap. The change in `osd.op_r_out_bytes`
from `perf dump osd` independently measures bytes returned across all
pools, including metadata. It cannot identify a segment on its own.

## Result

Both SLO requests must reach the manifest. The trigger has no query or
Range header.

- **REPRODUCED** requires complete read coverage of all three segments
  and at least 9 MiB returned by the OSD.
- **NOT_REPRODUCED** requires no segment data read and less than 3 MiB
  returned. Segment metadata operations are allowed.
- **No result** if setup, a request or a control fails, the history fills
  or loses entries, request IDs repeat in a window, the marker is missing, a counter
  is missing or decreases, or an unexpected object or unknown operation
  makes attribution uncertain. Partial reads and disagreement between
  coverage and byte counts also fail the test.

## Not covered

This measures OSD replies. Physical disk I/O, striped or nested segments,
ranged requests, S3 access to the SLO and multi-OSD deployments are outside
the experiment.
