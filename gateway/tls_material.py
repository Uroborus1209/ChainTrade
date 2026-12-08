"""Create a private, ephemeral CA and server key; never alter system trust."""
import pathlib,subprocess,ssl,os,shutil,hashlib

def generate(root,days=7):
    root=pathlib.Path(root);root.mkdir(mode=0o700)
    def cmd(*args):
        subprocess.run(['openssl',*args],cwd=root,stdout=subprocess.DEVNULL,stderr=subprocess.DEVNULL,check=True,timeout=60)
    cmd('req','-x509','-newkey','rsa:2048','-nodes','-sha256','-days',str(days),'-subj','/CN=ChainTrade Local Acceptance CA','-keyout','ca.key','-out','ca.crt','-addext','basicConstraints=critical,CA:TRUE,pathlen:0','-addext','keyUsage=critical,keyCertSign,cRLSign')
    cmd('req','-new','-newkey','rsa:2048','-nodes','-sha256','-subj','/CN=ChainTrade Local Gateway','-keyout','server.key','-out','server.csr')
    (root/'extensions.cnf').write_text('basicConstraints=critical,CA:FALSE\nkeyUsage=critical,digitalSignature,keyEncipherment\nextendedKeyUsage=serverAuth\nsubjectAltName=IP:127.0.0.1\n')
    cmd('x509','-req','-in','server.csr','-CA','ca.crt','-CAkey','ca.key','-CAcreateserial','-days',str(days),'-sha256','-extfile','extensions.cnf','-out','server.crt')
    for p in root.iterdir():p.chmod(0o600)
    cmd('verify','-CAfile','ca.crt','-purpose','sslserver','-verify_ip','127.0.0.1','server.crt')
    # CA 签名密钥签发后不再需要；仅删除本次新生成的密钥。
    (root/'ca.key').unlink()
    return root

def context(root):
    ctx=ssl.create_default_context(cafile=str(pathlib.Path(root)/'ca.crt'));ctx.minimum_version=ssl.TLSVersion.TLSv1_2
    return ctx

def browser_home(root,ca):
    root=pathlib.Path(root);root.mkdir(mode=0o700);data=root/'.local/share';data.mkdir(parents=True,mode=0o700)
    if not shutil.which('certutil'):raise ValueError('certutil missing: install libnss3-tools before running browser acceptance')
    for db in (root/'.pki/nssdb',data/'pki/nssdb'):
        db.mkdir(parents=True,mode=0o700)
        for args in (['-N','--empty-password'],['-A','-n','ChainTrade Local Acceptance CA','-t','C,,','-i',str(ca)],['-L','-n','ChainTrade Local Acceptance CA']):
            subprocess.run(['certutil','-d','sql:'+str(db),*args],stdout=subprocess.DEVNULL,stderr=subprocess.DEVNULL,check=True,timeout=30)
    return root

def summary(root):
    def fp(name):return hashlib.sha256(ssl.PEM_cert_to_DER_cert((root/name).read_text())).hexdigest()
    return dict(ca_der_sha256=fp('ca.crt'),server_der_sha256=fp('server.crt'),san=['IP:127.0.0.1'],validity_days=7,ca_signing_key_removed=True,system_trust_modified=False,private_keys_archived=False)
