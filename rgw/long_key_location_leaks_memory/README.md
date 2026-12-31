# The Location of a multipart upload with a long key

## Defect

The answer to `CompleteMultipartUpload` has the address of the object in the element
`Location`. If the address has more than 1023 characters, the affected versions cut it
off and append bytes from the memory of the gateway (Ceph Tracker 68658). A client
gets a wrong address and possibly a document that it cannot parse.

`XMLFormatter::dump_format_va` in
[v19.2.2 Formatter.cc](https://github.com/ceph/ceph/blob/v19.2.2/src/common/Formatter.cc)
formats the text into a buffer of 1 KiB and then reads the full length from it.
[v19.2.3](https://github.com/ceph/ceph/blob/v19.2.3/src/common/Formatter.cc) uses a
larger buffer for a longer text.

Quincy has no correction. Reef is corrected in 18.2.5 and Squid in 19.2.3. [experiment.json](experiment.json) lists the comparison set.

## Procedure

```sh
./experiment run rgw/long_key_location_leaks_memory
```

One cluster with one OSD and one gateway. `osd_max_object_name_len` has the default of
Ceph, because the test clusters allow only shorter names. The test completes two
multipart uploads with one part and reads the element from the bytes of the answers. The
uploads use one cluster, because neither changes it for the other.

1. As the control, an upload with a short key must have its address as `Location`.
2. The trigger is an upload with a key of 1020 characters, whose address is longer
   than the buffer.

The test only prints lengths, because the answer can have any data of the gateway.

## Result

- `REPRODUCED`: only the first 1023 characters of `Location` are those of the address,
  and other bytes follow them.
- `NOT_REPRODUCED`: `Location` is the address, and the document is valid.
- Any other text fails the run.

## Not covered

What the additional bytes are, and other answers that use the same function.
