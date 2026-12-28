# Concurrent lock requests in the client admin socket

## Defect

A diagnostic tool reading `mds_requests` must be able to identify every
blocked request. In Squid through 19.2.6 and Tentacle 20.2.0,
`Client::dump_mds_requests` writes sibling objects with the same key,
`request`. A JSON decoder that keeps the last value loses an earlier
transaction. Squid 19.2.7 and Tentacle 20.2.1 wrap the objects in an array.
Compare `src/client/Client.cc` at those tags (Ceph Tracker 73639).

## Procedure

Run `go run ./cmd/experiment run cephfs/mds_requests_json` on Linux with
Docker. The selected image supplies both the cluster and the Python
libcephfs clients. One mount locks two files. A second mount must encounter
contention on both before it starts two blocking calls. The test reads one
reply with and without duplicate preservation. It checks the two inodes and
distinct transaction IDs, releases the locks separately, verifies which
waiter completes and checks for outstanding locks before and after.

## Result

Losing exactly one identity means `REPRODUCED`. Retaining both means
`NOT_REPRODUCED`. Unexpected identities or incomplete observations fail
the test.

## Not covered

This checks diagnostic output, not lock fairness.
