# Reads of an encrypted image during its migration

## Defect

An image can be used while it is migrated into a pool. Until its data is copied, a read
gets it from the source. If the image is encrypted and a client has loaded the
encryption, the affected versions return the encrypted bytes and report success (Ceph
Tracker 53674).

`ImageDispatch<I>::read` in
[v17.2.7 ImageDispatch.cc](https://github.com/ceph/ceph/blob/v17.2.7/src/librbd/migration/ImageDispatch.cc)
answers a read from the source before the layer that decrypts data gets it.
It also uses the offset of the client in the encrypted image, so a read of the first
bytes returns the header of the encryption.
[v17.2.8](https://github.com/ceph/ceph/blob/v17.2.8/src/librbd/migration/ImageDispatch.cc)
decrypts the data there.

Quincy is corrected in 17.2.8, Reef in 18.2.5 and Squid in 19.2.1.
[experiment.json](experiment.json) lists the comparison set.

Reef 18.2.4 and Squid 19.2.0 are not in the set, because the client cannot read there. It
ends with a division by zero when it loads the encryption of the new image. These releases
also load it for the source, and `LoadRequest` in
[v18.2.4 LoadRequest.cc](https://github.com/ceph/ceph/blob/v18.2.4/src/librbd/crypto/luks/LoadRequest.cc)
divides by the stripe period, which is zero for a source that is a file.

## Procedure

```sh
./experiment run rbd/encrypted_migration_source_returns_ciphertext
```

One cluster with one OSD and a pool. The test formats an image of 16 MiB with LUKS1,
writes 1 MiB of a pattern with the encryption loaded, and exports the encrypted image to
a file. It then prepares the migration of this file into a new image with `import-only`.
Reads and writes with the encryption loaded use the Python binding of librbd.

1. As the first control, the original image must return the pattern.
2. The trigger is a read of the new image with the encryption loaded, before the
   migration is executed.
3. As the second control, the new image must return the pattern after the migration is
   executed and committed.

## Result

- `REPRODUCED`: the read during the migration returns bytes of the encrypted file.
- `NOT_REPRODUCED`: it returns the pattern.
- Any other data, or an error, fails the run.

## Not covered

The abort of the client on Reef 18.2.4 and Squid 19.2.0, the format LUKS2, other sources
than a raw file, and writes during the migration.
