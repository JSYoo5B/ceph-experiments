# RGW reads and bucket deletion with external Vault keys

## Behavior

RGW needs an external key service to read SSE-KMS objects and to delete the
key of an SSE-S3 bucket. The experiment observes reads while Vault refuses
the token or is unreachable, and what happens to the key when its bucket is
deleted.

The relevant branch is in `src/rgw/rgw_kms.cc`. [Squid v19.2.5](https://github.com/ceph/ceph/blob/v19.2.5/src/rgw/rgw_kms.cc#L688-L702)
returns `-EINVAL` if the configuration POST returns a nonempty body.
[Tentacle v20.2.4](https://github.com/ceph/ceph/blob/v20.2.4/src/rgw/rgw_kms.cc#L688-L700)
and [Umbrella v21.2.0](https://github.com/ceph/ceph/blob/v21.2.0/src/rgw/rgw_kms.cc#L703-L715)
proceed to DELETE after a successful POST. The test checks the requests and
key state independently of the Ceph tag.

## Procedure

Run `./experiment run rgw/kms_failure_modes` from the repository
root. The runner compares the Squid, Tentacle and Umbrella builds in
[experiment.json](experiment.json). A pass requires all controls
and one consistent pair of key outcomes. There is no defect verdict.

Use a Linux Docker engine with bridge networking and published ports. The
test starts a single-OSD cluster, two HTTPS gateways and a disposable
`hashicorp/vault:1.21.4` dev server. Vault stays fixed so that its API responses
and audit format are the same across Ceph builds. Only the first gateway
trusts the Vault CA. Both serve as controls for requests independent of Vault.
The test generates its own credentials and key material. It needs no existing
Vault or S3 account. The two parts below run one after the other on the same
cluster, because the first one leaves Vault as it was.

### SSE-KMS reads

The trusted gateway writes and reads an object using a KV v2 key. Vault then
revokes the gateway's read token and must reject its lookup. GET must return
403 `AccessDenied` while the listing retains the same key, ETag and size.
Replacing the token file by rename must restore the original bytes and
encryption mode without restarting RGW.

The test detaches Vault from the cluster bridge and checks that the endpoint
is gone. RGW's curl low-speed interval is set to five seconds in
[setup.yaml](setup.yaml) to bound a stalled connection. The encrypted GET must return 500. Both gateways must
still read a plain object and list the encrypted object unchanged. After
Vault rejoins at the original address, the test checks the exact encrypted
object contents, listing and Vault metadata again.

### SSE-S3 bucket keys

For each of two buckets, the test enables default AES256 encryption, checks
a write and read without an explicit encryption header, then removes the
object. Vault must list exactly the bucket ID from RGW admin stats and an
unrelated control key. Bucket DELETE must return 204 and the next listing
must return 404 `NoSuchBucket`.

The first bucket allows Transit deletion. The second permits configuration
but withholds delete permission. The audit must show a successful key
configuration in each case.

## Result

Two patterns are accepted.

| With permission | Without permission |
| --- | --- |
| One completed delete and a 404 key lookup | Vault refuses deletion and the key remains |
| No delete request and the key remains | No delete request and the key remains |

A retained key must be readable and marked deletable. The control key must
survive. For five seconds after restoring permission, the second key must
remain and its audit counts must stay unchanged, including dispatched deletes
without replies. The test removes retained keys through Vault and verifies
absence. The objects and the user go away with the cluster.

## Not covered

The five-second window cannot exclude later retries. The experiment does not cover
key rotation, interrupted writes, other Vault versions or ciphertext on disk.
