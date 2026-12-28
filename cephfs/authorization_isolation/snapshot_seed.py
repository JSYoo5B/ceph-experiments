# Runs after preamble.py. Creates /dir1/child/file, the snapshot of /dir1 and
# the sibling /dir2.
fs = handle()
fs.mount(filesystem_name=sys.argv[1].encode())
for path in (b'/dir1', b'/dir1/child', b'/dir2'):
    fs.mkdir(path, 0o755)
write(fs, '/dir1/child/file', sys.argv[2])
fs.mkdir(b'/dir1/.snap/before-delete', 0o755)
fs.unmount()
fs.shutdown()
