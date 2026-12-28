# Runs after preamble.py. Reads, creates and makes a directory in /shared as
# one principal.
user, keyring, name, tag = sys.argv[1:]
fs = handle(user, keyring)
out = {'Mount': attempt(lambda: fs.mount(filesystem_name=name.encode()))}
if out['Mount'] == 'ok':
    out['Read'] = read(fs, '/shared/seed')
    out['Create'] = attempt(lambda: write(fs, '/shared/file-' + tag, tag))
    out['Mkdir'] = attempt(lambda: fs.mkdir(('/shared/dir-' + tag).encode(), 0o755))
    fs.unmount()
fs.shutdown()
print('PROBE ' + json.dumps(out))
