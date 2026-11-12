#!/usr/bin/env python3
"""Exercise scoped HTTP captures across isolated container network boundaries.

Uses synthetic data and locally available images; no host ports are published.
"""
import argparse, base64, json, re, secrets, subprocess, tempfile, time, urllib.parse
from pathlib import Path

root=Path(__file__).resolve().parent
parser=argparse.ArgumentParser(description=__doc__)
parser.add_argument('--image',required=True,help='Locally built MIM DevLab image')
parser.add_argument('--tools-image',default='golang:1.25.14',help='Local image with Go and Python 3')
args=parser.parse_args()
image=args.image
tools_image=args.tools_image
suffix=secrets.token_hex(4)
network='mim-devlab-transport-test-'+suffix
app='mim-devlab-transport-'+suffix
admin_client='mim-devlab-transport-admin-'+suffix
remote_client='mim-devlab-transport-client-'+suffix
origin='http://127.0.0.1:8025'
password=secrets.token_urlsafe(24)
redactions=[password]
started=[]
network_created=False

def run(args, data=None, timeout=30, check=True):
    result=subprocess.run(args,input=data,text=True,capture_output=True,timeout=timeout)
    if check and result.returncode:
        detail=result.stderr[-800:]
        for secret in redactions:
            if secret: detail=detail.replace(secret,'[redacted]')
        detail=re.sub(r'(?i)bearer\s+[^\s"\']+','Bearer [redacted]',detail)
        raise RuntimeError(f'{args[0]} {args[1]} failed ({result.returncode}): {detail}')
    return result

with tempfile.TemporaryDirectory(prefix='transport-container-',dir=root) as directory:
    temp=Path(directory); cert=temp/'cert.pem'; key=temp/'key.pem'; config=temp/'openssl.cnf'
    proxy_binary=temp/'proxy'
    run(['docker','run','--rm','--pull=never','--network','none','--read-only',
         '--tmpfs','/tmp:rw,nosuid,size=256m,mode=1777',
         '--env','GOCACHE=/tmp/go-cache','--env','CGO_ENABLED=0',
         '--mount',f'type=bind,src={root / "fixtures/sms-retry-proxy/main.go"},dst=/source/main.go,readonly',
         '--mount',f'type=bind,src={temp},dst=/work',
         tools_image,'go','build','-trimpath','-o','/work/proxy','/source/main.go'],timeout=120)
    config.write_text(f'''[req]\ndistinguished_name=dn\nx509_extensions=ext\nprompt=no\n[dn]\nCN={app}\n[ext]\nsubjectAltName=DNS:{app}\nbasicConstraints=critical,CA:TRUE\nkeyUsage=critical,digitalSignature,keyCertSign,keyEncipherment\nextendedKeyUsage=serverAuth\n''')
    run(['openssl','req','-x509','-newkey','rsa:2048','-nodes','-days','1','-config',str(config),'-keyout',str(key),'-out',str(cert)])
    key.chmod(0o644)
    envfile=temp/'app.env'
    envfile.write_text('\n'.join([
        'MP_LOCAL_AUTH=1',f'MP_LOCAL_ADMIN_PASSWORD={password}',f'MP_LOCAL_PUBLIC_URL={origin}',
        'MP_DATABASE=/tmp/devlab.db','MP_UI_BIND_ADDR=0.0.0.0:8025','MP_SMTP_BIND_ADDR=127.0.0.1:1025',
        'MP_SENDGRID_BIND_ADDR=0.0.0.0:8100','MP_TWILIO_BIND_ADDR=0.0.0.0:8200',
        'MP_OURSMS_BIND_ADDR=0.0.0.0:8201','MP_WEBHOOK_BIND_ADDR=0.0.0.0:8300',
        'MP_DISABLE_VERSION_CHECK=1','MP_VERBOSE=1'])+'\n')
    envfile.chmod(0o600)
    (temp/'request.py').write_text('''import base64, http.cookiejar, json, os, ssl, sys, urllib.error, urllib.request
p=json.load(sys.stdin)
jar=http.cookiejar.LWPCookieJar('/tmp/cookies.lwp')
if os.path.exists(jar.filename): jar.load(ignore_discard=True,ignore_expires=True)
class NoRedirect(urllib.request.HTTPRedirectHandler):
    def redirect_request(self,req,fp,code,msg,headers,newurl): return None
handlers=[urllib.request.ProxyHandler({}),urllib.request.HTTPCookieProcessor(jar),NoRedirect()]
if p['trusted']: handlers.append(urllib.request.HTTPSHandler(context=ssl.create_default_context(cafile='/fixture/cert.pem')))
opener=urllib.request.build_opener(*handlers)
data=base64.b64decode(p['body']) if p['body'] is not None else None
request=urllib.request.Request(p['url'],data=data,headers=p['headers'],method=p['method'])
try: response=opener.open(request,timeout=5)
except urllib.error.HTTPError as error: response=error
except urllib.error.URLError as error:
    if isinstance(error.reason,ssl.SSLCertVerificationError):
        print(json.dumps({'tls_error':True})); sys.exit(0)
    raise
with response: result={'status':response.status,'body':base64.b64encode(response.read()).decode()}
jar.save(ignore_discard=True,ignore_expires=True)
print(json.dumps(result))
''')
    def call(container,url,method='GET',body=None,headers=None,trusted=False):
        payload={'url':url,'method':method,'headers':headers or {},'trusted':trusted,
                 'body':base64.b64encode(body).decode() if body is not None else None}
        result=run(['docker','exec','-i',container,'python3','/fixture/request.py'],json.dumps(payload),timeout=10)
        response=json.loads(result.stdout)
        if response.get('tls_error'): return -1,b''
        return response['status'],base64.b64decode(response['body'])
    def api(method,path,data=None,want=200):
        headers={'Origin':origin}; body=None
        if data is not None:
            headers['Content-Type']='application/json'; body=json.dumps(data).encode()
        status,result=call(admin_client,origin+path,method,body,headers)
        if status!=want: raise RuntimeError(f'{path}: HTTP {status}, expected {want}')
        return json.loads(result) if result and 200<=status<300 else None
    try:
        run(['docker','network','create','--internal',network]); network_created=True
        if run(['docker','network','inspect',network,'--format','{{.Internal}}']).stdout.strip()!='true':
            raise RuntimeError('network is not internal')
        run(['docker','run','-d','--rm','--pull=never','--name',app,'--network',network,
             '--read-only','--user','65532:65532','--tmpfs','/tmp:rw,noexec,nosuid,size=32m,mode=1777',
             '--env-file',str(envfile),image]); started.append(app)
        for name,network_arg in ((admin_client,'container:'+app),(remote_client,network)):
            run(['docker','run','-d','--rm','--pull=never','--name',name,'--network',network_arg,
                 '--read-only','--cap-drop','ALL','--security-opt','no-new-privileges',
                 '--tmpfs','/tmp:rw,noexec,nosuid,size=8m,mode=1777',
                 '--mount',f'type=bind,src={temp},dst=/fixture,readonly',tools_image,'sleep','infinity'])
            started.append(name)
        deadline=time.monotonic()+30
        while time.monotonic()<deadline:
            try:
                if call(admin_client,origin+'/readyz')[0]==200: break
            except Exception: time.sleep(.15)
        else: raise RuntimeError('application readiness timed out')
        form=urllib.parse.urlencode({'username':'admin','password':password,'return_to':'/groups'}).encode()
        status,_=call(admin_client,origin+'/auth/login','POST',form,{'Origin':origin,'Content-Type':'application/x-www-form-urlencoded'})
        if status!=303: raise RuntimeError(f'login returned {status}')
        cookie_script="import http.cookiejar\nj=http.cookiejar.LWPCookieJar('/tmp/cookies.lwp'); j.load(ignore_discard=True,ignore_expires=True)\nv=[c.value for c in j if c.name=='messagepit_session']\nassert len(v)==1\nprint(v[0])"
        session_cookie=run(['docker','exec',admin_client,'python3','-c',cookie_script]).stdout.strip()
        if not session_cookie: raise RuntimeError('synthetic session cookie is missing')
        redactions.append(session_cookie)
        group=api('POST','/api/v1/groups',{'name':'Synthetic transport'},201)['id']
        projects=[api('POST',f'/api/v1/groups/{group}/projects',{'name':name},201)['id'] for name in ('A','B')]
        envs=[api('GET',f'/api/v1/projects/{project}/environments')['environments'][0]['id'] for project in projects]
        bases=[f'/api/v1/environments/{environment}' for environment in envs]
        token=api('POST',bases[0]+'/tokens',{'name':'synthetic transport','role':'developer','ttl_seconds':3600},201)
        redactions.append(token['secret'])
        bearer='Bearer '+token['secret']
        basic='Basic '+base64.b64encode(('ACtest:'+token['secret']).encode()).decode()
        redactions.append(basic)
        sendgrid=json.dumps({'from':{'email':'sender@example.test'},'subject':'Synthetic transport',
          'personalizations':[{'to':[{'email':'recipient@example.test'}]}],
          'content':[{'type':'text/plain','value':'Synthetic message'}]}).encode()
        twilio=urllib.parse.urlencode({'From':'+15550000001','To':'+15550000002','Body':'Synthetic message'}).encode()
        oursms=json.dumps({'src':'MIM','dests':['+15550000003'],'body':'Synthetic message'}).encode()
        adapters=[
          ('sendgrid',8100,8441,'/v3/mail/send',sendgrid,{'Authorization':bearer,'Content-Type':'application/json'},202),
          ('twilio',8200,8442,'/2010-04-01/Accounts/ACtest/Messages.json',twilio,{'Authorization':basic,'Content-Type':'application/x-www-form-urlencoded'},201),
          ('oursms',8201,8443,'/msgs/sms',oursms,{'Authorization':bearer,'Content-Type':'application/json'},202),
          ('webhook',8300,8444,'/synthetic',b'Synthetic message',{'Authorization':bearer,'Content-Type':'text/plain'},200)]
        ui_proxy='mim-devlab-transport-ui-'+suffix
        run(['docker','run','-d','--rm','--pull=never','--name',ui_proxy,'--network','container:'+app,
             '--read-only','--cap-drop','ALL','--security-opt','no-new-privileges',
             '--mount',f'type=bind,src={proxy_binary},dst=/proxy,readonly',
             '--mount',f'type=bind,src={cert},dst=/cert.pem,readonly',
             '--mount',f'type=bind,src={key},dst=/key.pem,readonly',
             tools_image,'/proxy','0.0.0.0:8440','http://127.0.0.1:8025','/cert.pem','/key.pem'])
        started.append(ui_proxy)
        for name,port,tls_port,path,body,headers,want in adapters:
            proxy='mim-devlab-transport-'+name+'-'+suffix
            run(['docker','run','-d','--rm','--pull=never','--name',proxy,'--network','container:'+app,
                 '--read-only','--cap-drop','ALL','--security-opt','no-new-privileges',
                 '--mount',f'type=bind,src={proxy_binary},dst=/proxy,readonly',
                 '--mount',f'type=bind,src={cert},dst=/cert.pem,readonly',
                 '--mount',f'type=bind,src={key},dst=/key.pem,readonly',
                 tools_image,'/proxy',f'0.0.0.0:{tls_port}',f'http://127.0.0.1:{port}','/cert.pem','/key.pem'])
            started.append(proxy)
        ports=','.join(str(port) for port in (8025,8440,*[port for item in adapters for port in (item[1],item[2])]))
        probe=f'import socket,time\nhost={app!r}\nports=[{ports}]\nfor port in ports:\n deadline=time.monotonic()+10\n while True:\n  try:\n   s=socket.create_connection((host,port),1); s.close(); break\n  except OSError:\n   if time.monotonic()>deadline: raise\n   time.sleep(.1)'
        run(['docker','exec',remote_client,'python3','-c',probe],timeout=30)
        spoof={'X-Forwarded-For':'127.0.0.1','X-Forwarded-Proto':'https','Forwarded':'for=127.0.0.1;proto=https'}
        session_headers={'Cookie':'messagepit_session='+session_cookie}|spoof
        for method,path in (('GET','/api/v1/me'),('POST','/auth/logout')):
            request_headers=session_headers|({'Origin':origin} if method=='POST' else {})
            status,_=call(remote_client,f'http://{app}:8025{path}',method,headers=request_headers)
            if status!=403: raise RuntimeError(f'remote plaintext session {method} {path} returned {status}, expected 403')
        if api('GET','/api/v1/me') is None: raise RuntimeError('denied plaintext logout invalidated the session')
        status,_=call(remote_client,f'https://{app}:8440/api/v1/me',headers=session_headers,trusted=True)
        if status!=200: raise RuntimeError(f'verified TLS proxy session returned {status}, expected 200')
        status,_=call(remote_client,f'https://{app}:8440/api/v1/me',headers=session_headers)
        if status!=-1: raise RuntimeError(f'UI proxy accepted an untrusted certificate: {status}')
        print('PASS: remote plaintext session replay and logout denied; verified TLS proxy session accepted',flush=True)
        for name,port,tls_port,path,body,headers,want in adapters:
            for extra in ({},spoof):
                status,_=call(remote_client,f'http://{app}:{port}{path}','POST',body,headers|extra)
                if status!=401: raise RuntimeError(f'{name} accepted remote plaintext: {status}')
        for base in bases:
            for kind in ('messages','sms','webhooks'):
                if api('GET',base+'/'+kind)['messages']: raise RuntimeError('rejected plaintext created a capture')
        print('PASS: all four providers reject remote plaintext and spoofed proxy headers without capture',flush=True)
        app_ip=run(['docker','inspect','--format','{{range .NetworkSettings.Networks}}{{.IPAddress}}{{end}}',app]).stdout.strip()
        if not app_ip: raise RuntimeError('application internal IP is unavailable')
        for name,port,tls_port,path,body,headers,want in adapters:
            status,_=call(remote_client,f'https://{app}:{tls_port}{path}','POST',body,headers)
            if status!=-1: raise RuntimeError(f'{name} accepted an untrusted certificate: {status}')
            status,_=call(remote_client,f'https://{app_ip}:{tls_port}{path}','POST',body,headers,trusted=True)
            if status!=-1: raise RuntimeError(f'{name} accepted the wrong TLS hostname: {status}')
        for base in bases:
            for kind in ('messages','sms','webhooks'):
                if api('GET',base+'/'+kind)['messages']: raise RuntimeError('failed TLS verification created a capture')
        print('PASS: untrusted certificates and hostname mismatches are rejected without capture',flush=True)
        for name,port,tls_port,path,body,headers,want in adapters:
            status,_=call(remote_client,f'https://{app}:{tls_port}{path}','POST',body,headers,trusted=True)
            if status!=want: raise RuntimeError(f'{name} verified TLS request returned {status}, expected {want}')
        counts=[len(api('GET',bases[0]+'/'+kind)['messages']) for kind in ('messages','sms','webhooks')]
        if counts!=[1,2,1]: raise RuntimeError(f'wrong scoped counts {counts}')
        for kind in ('messages','sms','webhooks'):
            if api('GET',bases[1]+'/'+kind)['messages']: raise RuntimeError('TLS captures crossed environments')
        print('PASS: verified TLS proxy captures email, both SMS shapes, and webhook in the token environment',flush=True)
        api('DELETE',bases[0]+'/tokens/'+token['token']['id'],want=204)
        for name,port,tls_port,path,body,headers,want in adapters:
            status,_=call(remote_client,f'https://{app}:{tls_port}{path}','POST',body,headers,trusted=True)
            if status!=401: raise RuntimeError(f'{name} accepted revoked token: {status}')
        if [len(api('GET',bases[0]+'/'+kind)['messages']) for kind in ('messages','sms','webhooks')]!=[1,2,1]:
            raise RuntimeError('a revoked credential created an additional capture')
        for kind in ('messages','sms','webhooks'):
            for item in api('GET',bases[0]+'/'+kind)['messages']:
                api('DELETE',bases[0]+'/'+kind+'/'+item['ID'],want=204)
            if api('GET',bases[0]+'/'+kind)['messages']: raise RuntimeError('synthetic captures remain')
        print('PASS: revoked token rejected by all providers; captures removed',flush=True)
        logs=run(['docker','logs',app])
        for value in redactions+['Synthetic message','Synthetic transport','sender@example.test','recipient@example.test']:
            if value and value in logs.stdout+logs.stderr: raise RuntimeError('synthetic credential or message appeared in application logs')
        print('PASS: selected synthetic credentials and content absent from verbose application logs',flush=True)
    finally:
        failures=[]
        for name in reversed(started):
            if run(['docker','stop','--time','5',name],check=False).returncode: failures.append(name)
        if network_created and run(['docker','network','rm',network],check=False).returncode: failures.append(network)
        if failures: raise RuntimeError('test cleanup failed for '+', '.join(failures))
