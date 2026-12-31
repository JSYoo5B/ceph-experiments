# RGW listener after a lack of file descriptors

## Defect

Each connection takes a file descriptor of the gateway, and their number has a
limit. In the affected versions a gateway that once reached the limit never
accepts a connection again, also when descriptors are free (Ceph Tracker 67338).
The process runs, but its clients get no answer until it is restarted.

`AsioFrontend::accept` in
[v19.2.0 rgw_asio_frontend.cc](https://github.com/ceph/ceph/blob/v19.2.0/src/rgw/rgw_asio_frontend.cc)
returns on every error and so never waits for the next connection.
[v19.2.1](https://github.com/ceph/ceph/blob/v19.2.1/src/rgw/rgw_asio_frontend.cc)
tries again after a pause of at most five seconds if a resource was missing.

Quincy and Reef have no correction. Squid is corrected in 19.2.1, and Tentacle has
the correction from 20.2.0. [experiment.json](experiment.json) lists the
comparison set.

## Procedure

```sh
./experiment run rgw/beast_stops_accepting_on_fd_exhaustion
```

One cluster with one OSD and one gateway. The Python programs of the experiment run in
the container of the gateway.

1. As a control, a GET must be answered.
2. The limit of the running gateway is lowered to 64 descriptors more than it has open.
   This way the gateway can start with any number.
3. The trigger is 200 idle connections, which are closed after five seconds. In
   this time the gateway must have reached the limit, and its log must say that it
   could not accept a connection. After five more seconds it must have free
   descriptors.
4. The test sends another GET and waits 30 seconds for the answer. Without one it
   reads in `/proc/net/tcp` whether the gateway has accepted the connection.

## Result

- `REPRODUCED`: the gateway runs, but the last GET got no answer in 30 seconds, and
  its connection was still not accepted.
- `NOT_REPRODUCED`: the last GET was answered.
- A connection that was accepted without an answer, one that was reset or closed, a
  flood that did not reach the limit and a gateway that ended fail the run.

## Not covered

A lack of memory or socket buffers, which the correction also covers, and HTTPS.
