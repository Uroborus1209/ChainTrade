"""Foreground owner of exactly two application services; never controls ChainMaker nodes."""
import os, pathlib, signal, socket, subprocess, sys, time, urllib.request
HOME=pathlib.Path.home(); APP_ROOT=pathlib.Path(__file__).resolve().parents[1]; BACKEND=pathlib.Path(os.environ.get('CHAINTRADE_BACKEND_DIR', APP_ROOT)).expanduser(); CMC=pathlib.Path(os.environ.get('CHAINMAKER_CMC_DIR', HOME/'chainmaker-go/tools/cmc')).expanduser(); NODE=os.environ.get('CHAINTRADE_NODE_BIN', 'node')

def ports_free():
 for port in (5173,8080):
  with socket.socket() as s:
   s.setsockopt(socket.SOL_SOCKET,socket.SO_REUSEADDR,1)
   try:s.bind(('127.0.0.1',port))
   except OSError as e:raise RuntimeError(f'Port {port} unavailable: {e}') from e

def healthy():
 try:
  with urllib.request.urlopen('http://127.0.0.1:5173/api/v1/health/live',timeout=2) as r:return r.status==200
 except OSError:return False

def supervise(run,commands,ready=healthy,timeout=90):
 run=pathlib.Path(run); stop=run/'stop_requested'; marker=run/'service_ready'; ended=run/'service_stopped'; children=[]; stopping=False
 if any(p.exists() or p.is_symlink() for p in (stop,marker,ended)):raise RuntimeError('service run already used')
 def handle(_sig,_frame):
  nonlocal stopping
  stopping=True
 old={s:signal.signal(s,handle) for s in (signal.SIGTERM,signal.SIGINT)}
 try:
  for name,args,cwd,env in commands:
   if stopping:return
   with (run/(name+'.log')).open('xb') as out:children.append(subprocess.Popen(args,cwd=cwd,env=env,stdout=out,stderr=subprocess.STDOUT,start_new_session=True))
  deadline=time.monotonic()+timeout; announced=False
  while not stopping and not stop.exists():
   if any(p.poll() is not None for p in children):raise RuntimeError('application service exited unexpectedly')
   if not announced:
    if ready():marker.write_text('READY\n');announced=True;print('APP_READY https://127.0.0.1:8443 (read-only demo)',flush=True)
    elif time.monotonic()>deadline:raise RuntimeError('application startup health check timed out')
   time.sleep(.25)
 finally:
  # 仅向本监督器创建且仍由其主进程持有的进程组发送信号。
  for p in children:
   if p.poll() is None:
    try:os.killpg(p.pid,signal.SIGTERM)
    except ProcessLookupError:pass
  for p in children:
   try:p.wait(timeout=10)
   except subprocess.TimeoutExpired:
    if p.poll() is None:os.killpg(p.pid,signal.SIGKILL)
    p.wait()
  ended.write_text('STOPPED\n');print('APP_STOPPED',flush=True)
  for s,h in old.items():signal.signal(s,h)

def main():
 if len(sys.argv)!=3:raise SystemExit('Usage: serve.py RUN FRONTEND')
 run,front=map(lambda x:pathlib.Path(x).resolve(strict=True),sys.argv[1:]);data=run/'live-data'
 if not (data/'database/app.db').is_file():raise RuntimeError('isolated database missing')
 if data.is_symlink() or data.resolve()==(HOME/'cross_border_trade_app_data').resolve():raise RuntimeError('refusing formal database')
 ports_free();env=dict(os.environ,CT_READONLY_DEMO='1',VITE_CT_READONLY_DEMO='1')
 supervise(run,[('server',[str(BACKEND/'bin/server_delivery_standard'),'--listen','127.0.0.1:8080','--data-root',str(data)],CMC,env),('vite',[NODE,'node_modules/vite/bin/vite.js'],front,env)])
if __name__=='__main__':main()
