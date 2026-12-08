"""Single-user, local read-only deployment. No node management or build dependency."""
import argparse, contextlib, fcntl, hashlib, http.client, json, os, pathlib, platform, re, shutil, socket, sqlite3, ssl, subprocess, sys, tempfile, time
ROOT=pathlib.Path(__file__).resolve().parents[1]; STATE=ROOT.with_name(ROOT.name+'.state'); HOME=pathlib.Path.home(); CMC=pathlib.Path(os.environ.get('CHAINMAKER_CMC_DIR', HOME/'chainmaker-go/tools/cmc')).expanduser(); BACKUP=pathlib.Path(os.environ.get('CHAINTRADE_BACKUP_DIR', HOME/'.local/share/chaintrade/backup')).expanduser()
sys.path.insert(0,str(ROOT/'gateway'))
import tls_material as tm
import serve

def need(x,msg):
    if not x:raise ValueError(msg)
def sha(p):
    with p.open('rb') as f:return hashlib.file_digest(f,'sha256').hexdigest() if hasattr(hashlib,'file_digest') else hashlib.sha256(f.read()).hexdigest()
def tree(root):
    need(root.is_dir() and root.resolve()==root.absolute(),'noncanonical directory');out={}
    for p in root.rglob('*'):
        need(not p.is_symlink() and (p.is_file() or p.is_dir()),'unsafe tree entry')
        if p.is_file():out[p.relative_to(root).as_posix()]=sha(p)
    return out
def manifest(path):
    out={}
    for line in path.read_text().splitlines():
        h,k=line.split('  ',1);p=pathlib.PurePosixPath(k);need(re.fullmatch('[0-9a-f]{64}',h) and not p.is_absolute() and '..' not in p.parts and str(p)==k and k not in out,'invalid manifest');out[k]=h
    need(bool(out),'empty manifest');return out
def atomic(path,text):
    fd,tmp=tempfile.mkstemp(dir=path.parent,prefix='.tmp-');p=pathlib.Path(tmp)
    try:
        with os.fdopen(fd,'w') as f:f.write(text)
        os.replace(p,path)
    finally:p.unlink(missing_ok=True)
def private_state():
    STATE.mkdir(mode=0o700,exist_ok=True);need(STATE.resolve()==STATE.absolute() and STATE.stat().st_uid==os.getuid() and STATE.stat().st_mode&0o077==0,'unsafe state directory')
def lockfile(name):
    return os.fdopen(os.open(STATE/name,os.O_RDWR|os.O_CREAT|os.O_NOFOLLOW,0o600),'r+')
def lease():
    f=lockfile('run.lock')
    try:fcntl.flock(f,fcntl.LOCK_EX|fcntl.LOCK_NB);return f
    except BlockingIOError:f.close();return None
def current(name,prefix):
    p=STATE/name;need(p.is_file() and not p.is_symlink(),'missing state pointer');v=p.read_text().strip();need(re.fullmatch(prefix+r'[A-Za-z0-9_-]{8,32}',v),'invalid state pointer');d=STATE/v;need(d.is_dir() and d.resolve()==d.absolute(),'invalid state directory');return d
def certdir():return current('cert.current','cert-')
def rundir():return current('run.current','run-')
def check_release():
    files=tree(ROOT);need(files.pop('SHA256SUMS',None) is not None and files==manifest(ROOT/'SHA256SUMS'),'release integrity failed');need(len(manifest(ROOT/'config/dist.sha256'))==30,'dist count');need(tree(ROOT/'frontend/dist')==manifest(ROOT/'config/dist.sha256'),'dist integrity');need(sha(ROOT/'bin/server_delivery_standard')=='017b8a5c91c526b4c245296a70ef925af6976d50d4bd952d817957925ee49707','backend fingerprint');need(os.access(ROOT/'bin/server_delivery_standard',os.X_OK),'backend not executable');need(platform.system()=='Linux' and platform.machine()=='x86_64' and CMC.is_dir(),'requires existing Linux x86_64 ChainMaker environment');need(shutil.which('openssl'),'openssl missing');return {'files':len(files),'manifest_sha256':sha(ROOT/'SHA256SUMS'),'runtime_node_required':False,'runtime_go_required':False,'loopback_only':True}
def check_backup(source):
    cfg=json.loads((ROOT/'config/backup_files.json').read_text());files=tree(source);need(files.pop('SHA256SUMS',None)==cfg['manifest_sha256'] and files==cfg['files'] and manifest(source/'SHA256SUMS')==files,'backup fingerprint mismatch');return files
def restore(source,dest):
    files=check_backup(source);need(not dest.exists() and not dest.is_symlink(),'data already exists; refusing overwrite');temp=pathlib.Path(tempfile.mkdtemp(prefix='.restore-',dir=dest.parent))
    try:
        for k in files:
            target=temp/k;target.parent.mkdir(parents=True,exist_ok=True);shutil.copyfile(source/k,target);target.chmod(0o600)
        need(tree(temp)==files and check_backup(source)==files,'restore mismatch')
        with contextlib.closing(sqlite3.connect((temp/'database/app.db').as_uri()+'?mode=ro&immutable=1',uri=True)) as db:
            need(db.execute('pragma integrity_check').fetchall()==[('ok',)] and not db.execute('pragma foreign_key_check').fetchall(),'SQLite invalid')
        need(not dest.exists() and not dest.is_symlink(),'restore destination appeared');temp.rename(dest)
    finally:
        if temp.exists():shutil.rmtree(temp)
    return len(files)
def verify_cert(d):
    for name in ('ca.crt','server.crt','server.key'):
        p=d/name;need(p.is_file() and not p.is_symlink(),'missing certificate material')
    need((d/'server.key').stat().st_mode&0o077==0 and not (d/'ca.key').exists(),'unsafe private key')
    def run(*args):return subprocess.check_output(['openssl',*args],stderr=subprocess.DEVNULL,text=True,timeout=15).strip()
    run('verify','-CAfile',str(d/'ca.crt'),'-purpose','sslserver','-verify_ip','127.0.0.1',str(d/'server.crt'));run('x509','-in',str(d/'server.crt'),'-checkend','86400','-noout')
    ctx=ssl.SSLContext(ssl.PROTOCOL_TLS_SERVER);ctx.load_cert_chain(str(d/'server.crt'),str(d/'server.key'))
    return dict(ca_sha256=sha(d/'ca.crt'),server_sha256=sha(d/'server.crt'),dates=run('x509','-in',str(d/'server.crt'),'-noout','-dates'),ca_path=str(d/'ca.crt'),minimum_remaining_seconds=86400)
def rotate():
    d=STATE/('cert-'+os.urandom(8).hex());tm.generate(d,days=90);info=verify_cert(d);atomic(STATE/'cert.current',d.name+'\n');return info

def healthy(d):
    con=http.client.HTTPSConnection('127.0.0.1',8443,timeout=2,context=tm.context(d))
    try:con.request('GET','/api/v1/health/live');r=con.getresponse();r.read();return r.status==200
    except (OSError,http.client.HTTPException):return False
    finally:con.close()
def ports_free():
    for port in (5173,8080,8443):
        with socket.socket() as s:s.setsockopt(socket.SOL_SOCKET,socket.SO_REUSEADDR,1);s.bind(('127.0.0.1',port))
def data_path():
    d=STATE/'live-data';need(d.is_dir() and d.resolve()==d.absolute() and (d/'database/app.db').is_file() and not (d/'database/app.db').is_symlink(),'init required');return d
def worker(run,cert,fd):
    # 进程退出时由操作系统释放继承的租约，包括异常退出。
    with os.fdopen(fd,'r+'):
        need(run==rundir() and cert==certdir(),'runtime pointer changed');data=data_path();env=dict(os.environ,CT_READONLY_DEMO='1');env.pop('VITE_CT_READONLY_DEMO',None)
        serve.supervise(run,[('server',[str(ROOT/'bin/server_delivery_standard'),'--listen','127.0.0.1:8080','--data-root',str(data)],CMC,env),('gateway',[sys.executable,'-B',str(ROOT/'gateway/tls_gateway.py'),str(ROOT/'frontend/dist'),str(cert/'server.crt'),str(cert/'server.key')],run,env)],ready=lambda:healthy(cert))
def start():
    check_release();data_path();cert=certdir();verify_cert(cert);f=lease();need(f is not None,'already running or starting');proc=None
    with f:
        ports_free();run=pathlib.Path(tempfile.mkdtemp(prefix='run-',dir=STATE));atomic(STATE/'run.current',run.name+'\n')
        with (run/'supervisor.private').open('xb') as log:
            proc=subprocess.Popen([sys.executable,'-B',__file__,'_worker',str(run),str(cert),str(f.fileno())],stdout=log,stderr=subprocess.STDOUT,start_new_session=True,pass_fds=(f.fileno(),))
        try:
            atomic(run/'owner.json',json.dumps({'pid':proc.pid,'start_ticks':int(pathlib.Path(f'/proc/{proc.pid}/stat').read_text().rsplit(')',1)[1].split()[19])}))
            end=time.monotonic()+120
            while time.monotonic()<end:
                need(proc.poll() is None,'supervisor exited');
                if (run/'service_ready').is_file() and healthy(cert):return {'state':'RUNNING','run':run.name,'pid':proc.pid,'url':'https://127.0.0.1:8443'}
                time.sleep(.25)
            raise ValueError('startup timed out')
        except BaseException:
            (run/'stop_requested').touch();raise

def status():
    f=lease()
    if f is not None:
        f.close();return {'state':'STOPPED'}
    run=rundir();owner=json.loads((run/'owner.json').read_text());pid=owner['pid']
    try:
        stat=pathlib.Path(f'/proc/{pid}/stat').read_text().rsplit(')',1)[1].split();valid=stat[0]!='Z' and int(stat[19])==owner['start_ticks']
    except (OSError,ValueError,IndexError):valid=False
    return {'state':'RUNNING' if valid and (run/'service_ready').is_file() and not (run/'service_stopped').exists() and healthy(certdir()) else 'STARTING_OR_UNHEALTHY','run':run.name,**owner}
def stop():
    f=lease()
    if f is not None:f.close();return {'state':'STOPPED','already_stopped':True}
    run=rundir();(run/'stop_requested').touch();end=time.monotonic()+45
    while time.monotonic()<end:
        f=lease()
        if f is not None:
            f.close();need((run/'service_stopped').is_file(),'supervisor exited without cleanup marker');ports_free();return {'state':'STOPPED','run':run.name,'ports_free':True}
        time.sleep(.25)
    raise ValueError('stop timed out; preserve state, no forced signal sent')
def logs():
    run=rundir();rows=[]
    if (run/'server.log').is_file():
        for l in (run/'server.log').read_text().splitlines():
            try:x=json.loads(l)
            except ValueError:continue
            if isinstance(x,dict) and x.get('method') in ('GET','HEAD','POST','PUT','PATCH','DELETE','OPTIONS') and isinstance(x.get('status'),int):rows.append({'method':x['method'],'status':x['status'],'duration_ms':x.get('duration_ms') if isinstance(x.get('duration_ms'),(int,float)) else None})
    return {'run':run.name,'recent_http':rows[-20:],'ready':(run/'service_ready').exists(),'stopped':(run/'service_stopped').exists()}
def main():
    os.umask(0o077)
    if len(sys.argv)==5 and sys.argv[1]=='_worker':worker(pathlib.Path(sys.argv[2]),pathlib.Path(sys.argv[3]),int(sys.argv[4]));return
    ap=argparse.ArgumentParser();ap.add_argument('command',choices=['check','init','start','status','stop','restart','logs','cert-status','cert-renew']);ap.add_argument('--backup',type=pathlib.Path,default=BACKUP);args=ap.parse_args();private_state()
    with lockfile('command.lock') as cmd:
        fcntl.flock(cmd,fcntl.LOCK_EX)
        c=args.command
        if c=='check':out=check_release()
        elif c=='init':
            check_release();f=lease();need(f is not None,'stop before init')
            with f:
                count=restore(args.backup.absolute(),STATE/'live-data');out={'files_restored':count,'certificate':rotate()}
        elif c=='cert-renew':
            check_release();data_path();f=lease();need(f is not None,'stop before certificate renewal')
            with f:ports_free();out=rotate()
        elif c=='cert-status':out=verify_cert(certdir())
        elif c=='start':out=start()
        elif c=='status':out=status()
        elif c=='stop':out=stop()
        elif c=='restart':stop();out=start()
        else:out=logs()
        print(json.dumps(out,ensure_ascii=False))
if __name__=='__main__':
    try:main()
    except Exception as e:print('appctl failed: '+type(e).__name__+': '+str(e),file=sys.stderr);sys.exit(1)
