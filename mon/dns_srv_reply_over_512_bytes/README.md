# Monitors from a long DNS SRV reply

## Defect

A client without monitor addresses in its configuration asks the DNS for the SRV
records of the monitors. The affected versions only have room for the first 512 bytes of
the reply (Ceph Tracker 68064). With a longer one a client can fail to find any monitor,
and then does not connect.

`DNSResolver::resolve_srv_hosts` in
[v20.2.6 dns_resolve.cc](https://github.com/ceph/ceph/blob/v20.2.6/src/common/dns_resolve.cc)
gives the resolver a buffer of `NS_PACKETSZ`, which is 512 bytes. The resolver fills it and
returns the length of the whole reply, so the client goes on to read the memory behind the
buffer. If this memory does not parse as a record, the client drops the records before it
too. So it is not certain that a client connects through the records that fit.
[v21.2.0](https://github.com/ceph/ceph/blob/v21.2.0/src/common/dns_resolve.cc) uses
`NS_MAXMSG`, the greatest size of a DNS message.

Quincy, Reef, Squid and Tentacle have no correction. Umbrella has it from 21.2.0.
[experiment.json](experiment.json) lists the comparison set.

## Procedure

```sh
./experiment run mon/dns_srv_reply_over_512_bytes
```

One cluster with three monitors. A small DNS server runs in the client container,
which asks no other one. It has two domains. One names a single monitor, and the
other all three. The name of this domain is so long that already the first record ends
behind 512 bytes, so the result does not depend on the memory behind the buffer. The server
truncates a reply of more than 512 bytes over UDP, so that the resolver asks again over TCP.

Both cases use this cluster and this server, and do the same with their domain:

1. A DNS query from the same container must get all records of the domain. The reply with
   one record must fit into 512 bytes, and the first record of the other reply must end
   behind them.
2. The test runs `ceph status`. The configuration has `mon_dns_srv_name` and no address of
   a monitor. With the short reply this is the control, which must succeed. With the long
   reply it is the trigger.

## Result

- `REPRODUCED`: the command failed with the message that it got no monitor from
  the DNS.
- `NOT_REPRODUCED`: the command printed the status of the cluster.
- A failure with another message fails the run, and so does a client whose DNS query
  failed. It prints `failed for service` before the same message.

## Not covered

Daemons that look for the monitors, and replies with addresses of more than 512
bytes.
