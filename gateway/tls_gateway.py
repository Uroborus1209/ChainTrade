"""Loopback-only acceptance gateway. Not a general-purpose production server."""
import http.client, http.server, json, mimetypes, pathlib, re, sys, ssl
from urllib.parse import urlsplit
FRONT='127.0.0.1:8443'; BACK='127.0.0.1:8080'; ORIGIN='https://'+FRONT
SECURITY_HEADERS={'X-Content-Type-Options':'nosniff','Referrer-Policy':'no-referrer','X-Frame-Options':'DENY','Content-Security-Policy':"default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data: blob:; font-src 'self' data:; connect-src 'self'; object-src 'none'; base-uri 'none'; frame-ancestors 'none'; form-action 'self'",'Permissions-Policy':'camera=(), microphone=(), geolocation=()'}
AUTH={'/api/v1/auth/login','/api/v1/auth/logout'}
REQUEST_HEADERS=('Accept','Content-Type','Cookie','X-CSRF-Token','Referer','Sec-Fetch-Site')
RESPONSE_HEADERS={'content-type','content-disposition','set-cookie','x-request-id','x-content-type-options','referrer-policy','content-security-policy','x-frame-options'}
MAX_BODY=16384; MAX_RESPONSE=21*1024*1024
SPA=re.compile(r'/(?:login|orders|orders/new|completion|logistics|files|regulatory|operations|profile|system|403|unavailable|orders/[A-Za-z0-9_-]+(?:/(?:completion|logistics|finance|manage))?)?')

def guard(method,headers,target,host=FRONT):
    if headers.get_all('Host',[]) != [host]:return 'ORIGIN_DENIED'
    if method not in ('GET','HEAD','POST'):return 'READONLY_DENIED'
    origins=headers.get_all('Origin',[]);sites=headers.get_all('Sec-Fetch-Site',[])
    if (origins and origins!=['https://'+host]) or (method=='POST' and not origins) or len(sites)>1 or sites and sites[0] not in ('same-origin','none'):return 'ORIGIN_DENIED'
    if headers.get_all('Transfer-Encoding',[]) or headers.get_all('Upgrade',[]) or any(len(headers.get_all(k,[]))>1 for k in REQUEST_HEADERS+('Content-Length',)):return 'INVALID_REQUEST'
    if not target.startswith('/') or target.startswith('//') or '#' in target or any(ord(x)<32 or ord(x)>126 for x in target) or len(target)>8192:return 'INVALID_REQUEST'
    path=target.split('?',1)[0]
    if '\\' in path or '%' in path or '//' in path or any(x in ('.','..') for x in path.split('/')):return 'INVALID_REQUEST'
    if method=='POST' and (target not in AUTH):return 'READONLY_DENIED'
    lengths=headers.get_all('Content-Length',[])
    if lengths and (not re.fullmatch(r'[0-9]{1,6}',lengths[0]) or int(lengths[0])>MAX_BODY):return 'INVALID_REQUEST'
    if method!='POST' and lengths and int(lengths[0])!=0:return 'INVALID_REQUEST'
    return None

def handler(root,backend=('127.0.0.1',8080),host=FRONT):
    root=pathlib.Path(root).resolve(strict=True)
    if not (root/'index.html').is_file():raise ValueError('dist missing index')
    if any(x.is_symlink() for x in root.rglob('*')):raise ValueError('dist symlink')
    class Gateway(http.server.BaseHTTPRequestHandler):
        protocol_version='HTTP/1.0';server_version='ChainTradeLocal';sys_version=''
        def setup(self):super().setup();self.connection.settimeout(100)
        def log_message(self,*args):pass # never log credentials, URLs or headers
        def handle_expect_100(self):self.fail(400,'INVALID_REQUEST');return False
        def fail(self,status,code):self.respond(status,json.dumps({'error':code},separators=(',',':')).encode(),[('Content-Type','application/json')])
        def respond(self,status,body,headers=(),length=None):
            self.send_response(status)
            for k,v in headers:
                if k.lower() not in {x.lower() for x in SECURITY_HEADERS}:self.send_header(k,v)
            for k,v in SECURITY_HEADERS.items():self.send_header(k,v)
            self.send_header('Cache-Control','no-store');self.send_header('Connection','close')
            if status not in (204,304):self.send_header('Content-Length',str(len(body) if length is None else length))
            self.end_headers();self.close_connection=True
            if self.command!='HEAD' and status not in (204,304):self.wfile.write(body)
        def dispatch(self):
            error=guard(self.command,self.headers,self.path,host)
            if error:return self.fail(400 if error=='INVALID_REQUEST' else 403,error)
            path=self.path.split('?',1)[0]
            if re.fullmatch(r'/api/v1/[A-Za-z0-9_/-]+',path):return self.proxy()
            if path.startswith('/api'):return self.fail(404,'NOT_FOUND')
            if self.command=='POST':return self.fail(403,'READONLY_DENIED')
            if path=='/index.html' or SPA.fullmatch(path):rel='index.html'
            elif re.fullmatch(r'/assets/[A-Za-z0-9_.-]+',path):rel=path[1:]
            else:return self.fail(404,'NOT_FOUND')
            f=root/rel
            if not f.is_file() or f.resolve()!=f:return self.fail(404,'NOT_FOUND')
            ct={'js':'text/javascript','css':'text/css','html':'text/html; charset=utf-8'}.get(f.suffix[1:],mimetypes.guess_type(str(f))[0] or 'application/octet-stream')
            return self.respond(200,f.read_bytes(),[('Content-Type',ct),('X-Content-Type-Options','nosniff')])
        def proxy(self):
            headers={k:self.headers[k] for k in REQUEST_HEADERS if k in self.headers};headers['Host']=f'{backend[0]}:{backend[1]}'
            if 'Origin' in self.headers:headers['Origin']='http://'+headers['Host']
            body=None
            if self.command=='POST':
                length=int(self.headers.get('Content-Length','0'));body=self.rfile.read(length)
                if len(body)!=length:return self.fail(400,'INVALID_REQUEST')
            conn=http.client.HTTPConnection(*backend,timeout=90)
            try:
                conn.request(self.command,self.path,body=body,headers=headers);res=conn.getresponse();raw=res.read(MAX_RESPONSE+1)
                if len(raw)>MAX_RESPONSE or 300<=res.status<400 or res.getheader('Content-Encoding','identity').lower()!='identity':return self.fail(502,'UPSTREAM_INVALID')
                h=[(k,v) for k,v in res.getheaders() if k.lower() in RESPONSE_HEADERS and k.lower()!='set-cookie'];length=None
                try:h.extend(('Set-Cookie',v) for v in secure_cookies(self.command,self.path,res.status,[v for k,v in res.getheaders() if k.lower()=='set-cookie']))
                except ValueError:return self.fail(502,'UPSTREAM_INVALID')
                if self.command=='HEAD':
                    value=res.getheader('Content-Length','0');length=int(value) if value.isdecimal() else 0
            except (OSError,http.client.HTTPException,ValueError):return self.fail(502,'UPSTREAM_UNAVAILABLE')
            finally:conn.close()
            return self.respond(res.status,raw,h,length)
        do_GET=do_HEAD=do_POST=do_PUT=do_PATCH=do_DELETE=do_OPTIONS=dispatch
    return Gateway

def secure_cookies(method,path,status,values):
    """Accept only the exact frozen auth cookie shape. Preserve Max-Age and values."""
    issue=(method,path,status)==('POST','/api/v1/auth/login',200)
    clear=method=='POST' and path=='/api/v1/auth/logout' and status in (204,401)
    if not (issue or clear):
        if values:raise ValueError('unexpected cookie response')
        return []
    if len(values)!=2:raise ValueError('expected two auth cookies')
    seen=set();out=[]
    for v in values:
        parts=[x.strip() for x in v.split(';')];name,sep,value=parts[0].partition('=')
        if not sep or name not in ('ct_session','ct_csrf') or name in seen:raise ValueError('cookie identity')
        seen.add(name)
        if issue and not re.fullmatch(r'[A-Za-z0-9_-]{43}',value) or clear and value!='':raise ValueError('cookie value shape')
        attrs={}
        for item in parts[1:]:
            k,eq,val=item.partition('=');k=k.lower()
            if k in attrs or not k:raise ValueError('duplicate cookie attribute')
            attrs[k]=val if eq else None
        expected={'path':'/','max-age':'28800' if issue else '0','samesite':'Strict'}
        if name=='ct_session':expected['httponly']=None
        if attrs!=expected:raise ValueError('unexpected frozen cookie attributes')
        out.append(v+'; Secure')
    return out

def tls_context(cert,key):
    ctx=ssl.SSLContext(ssl.PROTOCOL_TLS_SERVER);ctx.minimum_version=ssl.TLSVersion.TLSv1_2
    ctx.load_cert_chain(str(cert),str(key));ctx.set_alpn_protocols(['http/1.1']);return ctx

class Server(http.server.ThreadingHTTPServer):
    daemon_threads=True;allow_reuse_address=True

class TLSServer(Server):
    def __init__(self,address,handler_cls,context):
        self.context=context;super().__init__(address,handler_cls)
    def handle_error(self,request,client_address):
        print("GATEWAY_CONNECTION_ERROR",file=sys.stderr,flush=True)
    def process_request_thread(self,request,client_address):
        try:
            request.settimeout(10)
            request=self.context.wrap_socket(request,server_side=True)
        except (OSError,ssl.SSLError):
            request.close();return
        super().process_request_thread(request,client_address)

if __name__=='__main__':
    if len(sys.argv)!=4:raise SystemExit('Usage: tls_gateway.py DIST CERT KEY')
    with TLSServer(('127.0.0.1',8443),handler(sys.argv[1]),tls_context(*sys.argv[2:])) as server:server.serve_forever()
