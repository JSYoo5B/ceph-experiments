# Runs after preamble.py. Writes one file as the administrator and prints the
# name of the RADOS object that holds its first bytes.
name, path, data = sys.argv[1:]
fs = handle()
fs.mount(filesystem_name=name.encode())
write(fs, path + '/data', data)
ino = fs.stat((path + '/data').encode()).st_ino
fs.unmount()
fs.shutdown()
print('PROBE ' + json.dumps({'Object': '%x.00000000' % ino}))
