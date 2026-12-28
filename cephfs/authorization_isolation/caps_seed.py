# Runs after preamble.py. Creates the world-writable /shared with a seed file
# on each filesystem.
for name in sys.argv[1:]:
    fs = handle()
    fs.mount(filesystem_name=name.encode())
    fs.mkdir(b'/shared', 0o777)
    fs.chmod(b'/shared', 0o777)
    write(fs, '/shared/seed', 'seed-of-' + name)
    fs.unmount()
    fs.shutdown()
