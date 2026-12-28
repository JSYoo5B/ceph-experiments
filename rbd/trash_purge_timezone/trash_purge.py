# Has two modes. "move" creates the images of a pool, moves them to its trash and
# reports the trash. "purge" purges the trash of a pool with a timezone-aware
# datetime of the instant it is given, in seconds since the epoch, and reports
# the trash before and after. It runs in the client process timezone its
# environment gives it.
import calendar,datetime,json,sys,time
import rados,rbd
mode,pool=sys.argv[1],sys.argv[2]
def epoch(d):
    return int(d.timestamp()) if d.tzinfo else calendar.timegm(d.timetuple())
def trash(r,ioctx):
    return sorted(({'id':e['id'],'name':e['name'],'deadline':epoch(e['deferment_end_time'])} for e in r.trash_list(ioctx)),key=lambda e:e['name'])
with rados.Rados(conffile='/etc/ceph/ceph.conf',conf={'keyring':'/etc/ceph/ceph.client.admin.keyring','rados_osd_op_timeout':'30','rados_mon_op_timeout':'30'}) as cluster:
    with cluster.open_ioctx(pool) as ioctx:
        r=rbd.RBD()
        out={'utc_offset':-time.timezone}
        if mode=='move':
            out['started']=int(time.time())
            for name,delay in json.loads(sys.argv[3]).items():
                r.create(ioctx,name,1<<20)
                r.trash_move(ioctx,name,delay)
            out['moved']=int(time.time())
            out['before']=trash(r,ioctx)
        else:
            cutoff=datetime.datetime.fromtimestamp(int(sys.argv[3]),datetime.timezone.utc)
            out.update({'cutoff':int(cutoff.timestamp()),'mktime':int(time.mktime(cutoff.timetuple()))})
            out['before']=trash(r,ioctx)
            r.trash_purge(ioctx,cutoff)
            out['after']=trash(r,ioctx)
        print(json.dumps(out))
