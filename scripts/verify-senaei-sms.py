#!/usr/bin/env python3
"""Exercise a checked-out Senaei SMS service against an isolated local image.

The selected source is copied and the vendor directory is mounted read-only.
Only synthetic settings and records are used; an existing local image is required.
"""
import argparse, base64, hashlib, json, re, secrets, subprocess, tempfile, time, urllib.parse
from pathlib import Path

root=Path(__file__).resolve().parent
parser=argparse.ArgumentParser(description=__doc__)
parser.add_argument('--app-repository',type=Path,required=True)
parser.add_argument('--source-ref',required=True,help='Commit containing the SMS service and helpers')
parser.add_argument('--image',required=True,help='Locally built MIM DevLab image')
parser.add_argument('--php-image',default='php:8.4-cli-alpine3.23')
parser.add_argument('--tools-image',default='golang:1.25.14',help='Local image with Go and Python 3')
args=parser.parse_args()
repo=args.app_repository.resolve()
source_ref=subprocess.check_output(
    ['git','rev-parse','--verify','--end-of-options',f'{args.source_ref}^{{commit}}'],
    cwd=repo,text=True).strip()
image=args.image
php_image=args.php_image
proxy_image=args.tools_image
suffix=secrets.token_hex(4)
network='mim-devlab-sms-test-'+suffix
app='mim-devlab-sms-'+suffix
proxy='mim-devlab-sms-proxy-'+suffix
controller='mim-devlab-sms-controller-'+suffix
origin='http://127.0.0.1:8025'
password=secrets.token_urlsafe(24)
secrets_to_redact=[password]
created_network=started_app=started_proxy=started_controller=False
print('Selected application commit: '+source_ref,flush=True)

def run(args, *, input_data=None, timeout=30, check=True):
    result=subprocess.run(args,input=input_data,text=True,capture_output=True,timeout=timeout)
    if check and result.returncode:
        detail=result.stderr[-800:]
        for value in secrets_to_redact:
            if value: detail=detail.replace(value,'[redacted]')
        detail=re.sub(r'(?i)bearer\s+[^\s"\']+','Bearer [redacted]',detail)
        raise RuntimeError(f'{args[0]} {args[1]} failed ({result.returncode}): {detail}')
    return result

def status_hash():
    data=subprocess.check_output(['git','status','--porcelain=v1','-z','--untracked-files=no'],cwd=repo)
    return hashlib.sha256(data).hexdigest()

before=status_hash()
with tempfile.TemporaryDirectory(prefix='oursms-container-',dir=root) as directory:
    temp=Path(directory)
    proxy_binary=temp/'sms-retry-proxy'
    run(['docker','run','--rm','--pull=never','--network','none','--read-only',
         '--tmpfs','/tmp:rw,nosuid,size=256m,mode=1777',
         '--env','GOCACHE=/tmp/go-cache','--env','CGO_ENABLED=0',
         '--mount',f'type=bind,src={root / "fixtures/sms-retry-proxy/main.go"},dst=/source/main.go,readonly',
         '--mount',f'type=bind,src={temp},dst=/work',
         proxy_image,'go','build','-trimpath','-o','/work/sms-retry-proxy','/source/main.go'],timeout=120)
    app_source=temp/'app'
    for relative in ('app/helpers.php','app/Services/Sms/SmsServiceInterface.php','app/Services/Sms/SmsService.php'):
        data=subprocess.check_output(['git','show',f'{source_ref}:{relative}'],cwd=repo)
        target=temp/relative; target.parent.mkdir(parents=True,exist_ok=True); target.write_bytes(data)
    config=temp/'openssl.cnf'; cert=temp/'cert.pem'; key=temp/'key.pem'
    config.write_text(f'''[req]\ndistinguished_name=dn\nx509_extensions=ext\nprompt=no\n[dn]\nCN={app}\n[ext]\nsubjectAltName=DNS:{app}\nbasicConstraints=critical,CA:TRUE\nkeyUsage=critical,digitalSignature,keyCertSign,keyEncipherment\nextendedKeyUsage=serverAuth\n''')
    run(['openssl','req','-x509','-newkey','rsa:2048','-nodes','-days','1','-config',str(config),'-keyout',str(key),'-out',str(cert)])
    key.chmod(0o644)  # Synthetic key, inside an owner-only temporary directory.
    envfile=temp/'app.env'
    envfile.write_text('\n'.join([
        'MP_LOCAL_AUTH=1',f'MP_LOCAL_ADMIN_PASSWORD={password}',f'MP_LOCAL_PUBLIC_URL={origin}',
        'MP_DATABASE=/tmp/devlab.db','MP_UI_BIND_ADDR=127.0.0.1:8025','MP_SMTP_BIND_ADDR=127.0.0.1:1025',
        'MP_OURSMS_BIND_ADDR=127.0.0.1:8201','MP_DISABLE_VERSION_CHECK=1','MP_VERBOSE=1',
    ])+'\n')
    envfile.chmod(0o600)
    control_script=temp/'control.py'
    control_script.write_text('''import base64, http.cookiejar, json, os, sys, urllib.error, urllib.request
payload=json.load(sys.stdin)
jar=http.cookiejar.LWPCookieJar('/tmp/cookies.lwp')
if os.path.exists(jar.filename): jar.load(ignore_discard=True,ignore_expires=True)
class NoRedirect(urllib.request.HTTPRedirectHandler):
    def redirect_request(self,req,fp,code,msg,headers,newurl): return None
opener=urllib.request.build_opener(urllib.request.ProxyHandler({}),urllib.request.HTTPCookieProcessor(jar),NoRedirect())
body=base64.b64decode(payload['body']) if payload['body'] is not None else None
request=urllib.request.Request(payload['url'],data=body,headers=payload['headers'],method=payload['method'])
try: response=opener.open(request,timeout=5)
except urllib.error.HTTPError as error: response=error
with response: result={'status':response.status,'body':base64.b64encode(response.read()).decode()}
jar.save(ignore_discard=True,ignore_expires=True)
print(json.dumps(result))
''')
    def client(): return None
    def call(_opener, url, method='GET', body=None, headers=None):
        request={'url':url,'method':method,'headers':headers or {},
                 'body':base64.b64encode(body).decode() if body is not None else None}
        result=run(['docker','exec','-i',controller,'python3','/fixture/control.py'],
                   input_data=json.dumps(request),timeout=10)
        response=json.loads(result.stdout)
        return response['status'],base64.b64decode(response['body'])
    def api(opener, base, method, path, data=None, wanted=200):
        headers={'Origin':base}
        body=None
        if data is not None:
            headers['Content-Type']='application/json'; body=json.dumps(data).encode()
        status,result=call(opener,base+path,method,body,headers)
        if status!=wanted: raise RuntimeError(f'{path}: HTTP {status}, expected {wanted}')
        return json.loads(result) if result and 200<=status<300 else None
    def sign_in(opener, base, username, secret):
        form=urllib.parse.urlencode({'username':username,'password':secret,'return_to':'/groups'}).encode()
        status,_=call(opener,base+'/auth/login','POST',form,{'Origin':base,'Content-Type':'application/x-www-form-urlencoded'})
        if status!=303: raise RuntimeError(f'local sign-in: HTTP {status}, expected 303')
    php=temp/'client.php'
    php.write_text('''<?php
use Illuminate\\Container\\Container;
use Illuminate\\Config\\Repository;
use Illuminate\\Http\\Client\\Factory;
use Illuminate\\Support\\Facades\\Facade;
use Psr\\Log\\AbstractLogger;
require '/app/vendor/autoload.php';
$input = json_decode(stream_get_contents(STDIN), true, 512, JSON_THROW_ON_ERROR);
putenv('SMS_BASE_URL='.$input['url']);
putenv('SMS_TOKEN='.$input['token']);
putenv('SMS_SRC='.$input['src']);
putenv('SMS_RETRY=3');
$container = new Container();
Container::setInstance($container);
$container->instance('config', new Repository(['services' => ['sms' => [
    'base_url' => getenv('SMS_BASE_URL'), 'token' => getenv('SMS_TOKEN'),
    'src' => getenv('SMS_SRC'), 'retry' => (int) getenv('SMS_RETRY'),
]]]));
$factory = new Factory();
$factory->globalOptions(['verify' => $input['trusted'] ? '/fixture/cert.pem' : true, 'timeout' => 5, 'connect_timeout' => 3]);
$container->instance(Factory::class, $factory);
$logger = new class extends AbstractLogger {
    public array $messages = [];
    public function log($level, string|Stringable $message, array $context = []): void {
        $this->messages[] = str_replace(getenv('SMS_TOKEN'), '[redacted]', (string) $message);
    }
};
$container->instance('log', $logger);
Facade::setFacadeApplication($container);
$service = new App\\Services\\Sms\\SmsService();
$success = $service->send($input['destinations'], $input['body']);
echo json_encode(['success' => $success, 'diagnostic' => $logger->messages], JSON_THROW_ON_ERROR);
''')
    mounts=['--mount',f'type=bind,src={repo / "vendor"},dst=/app/vendor,readonly',
            '--mount',f'type=bind,src={app_source},dst=/app/app,readonly',
            '--mount',f'type=bind,src={temp},dst=/fixture,readonly']
    proxy_env=['--env','HTTP_PROXY=','--env','HTTPS_PROXY=','--env','ALL_PROXY=',
               '--env','http_proxy=','--env','https_proxy=','--env','all_proxy=',
               '--env',f'NO_PROXY={app},localhost,127.0.0.1']
    last_diagnostic=[]
    def php_call(secret, url, trusted=True, destinations=None):
        global last_diagnostic
        payload={'token':secret,'url':url,'trusted':trusted,'src':'MIM-TEST',
                 'destinations':destinations or ['+15550000001','+15550000002'],
                 'body':'Synthetic code: 123456'}
        cmd=['docker','run','--rm','-i','--pull=never','--network',network,*proxy_env,*mounts,php_image,'php','-d','display_errors=stderr','/fixture/client.php']
        result=run(cmd,input_data=json.dumps(payload),timeout=35)
        try: response=json.loads(result.stdout)
        except json.JSONDecodeError:
            diagnostic=result.stdout[-800:]
            for value in secrets_to_redact:
                if value: diagnostic=diagnostic.replace(value,'[redacted]')
            raise RuntimeError('synthetic Laravel client returned non-JSON output: '+diagnostic)
        if set(response)!= {'success','diagnostic'} or not isinstance(response['success'],bool):
            raise RuntimeError('synthetic Laravel client returned an unexpected result')
        last_diagnostic=response['diagnostic']
        return response['success']
    try:
        run(['docker','network','create','--internal',network]); created_network=True
        if run(['docker','network','inspect',network,'--format','{{.Internal}}']).stdout.strip()!='true':
            raise RuntimeError('test Docker network was not isolated')
        run(['docker','run','-d','--rm','--pull=never','--name',app,'--network',network,
             '--read-only','--user','65532:65532',
             '--tmpfs','/tmp:rw,noexec,nosuid,size=32m,mode=1777','--env-file',str(envfile),
             image,'--sendgrid','','--twilio','','--webhook',''])
        started_app=True
        run(['docker','run','-d','--rm','--pull=never','--name',controller,'--network','container:'+app,
             '--read-only','--cap-drop','ALL','--security-opt','no-new-privileges',
             '--tmpfs','/tmp:rw,noexec,nosuid,size=8m,mode=1777',
             '--mount',f'type=bind,src={temp},dst=/fixture,readonly',proxy_image,'sleep','infinity'])
        started_controller=True
        deadline=time.monotonic()+30
        while time.monotonic()<deadline:
            try:
                if call(client(),origin+'/readyz')[0]==200: break
            except Exception: time.sleep(.1)
        else: raise RuntimeError('isolated application readiness timed out')
        admin=client(); sign_in(admin,origin,'admin',password)
        group=api(admin,origin,'POST','/api/v1/groups',{'name':'SMS contract test'},201)['id']
        projects=[api(admin,origin,'POST',f'/api/v1/groups/{group}/projects',{'name':name},201)['id'] for name in ('A','B')]
        envs=[api(admin,origin,'GET',f'/api/v1/projects/{project}/environments')['environments'][0]['id'] for project in projects]
        bases=[f'/api/v1/environments/{environment}' for environment in envs]
        writer_a=api(admin,origin,'POST',bases[0]+'/tokens',{'name':'writer A','role':'developer','ttl_seconds':3600},201)
        writer_b=api(admin,origin,'POST',bases[1]+'/tokens',{'name':'writer B','role':'developer','ttl_seconds':3600},201)
        viewer=api(admin,origin,'POST',bases[0]+'/tokens',{'name':'viewer','role':'viewer','ttl_seconds':3600},201)
        secrets_to_redact.extend([writer_a['secret'],writer_b['secret'],viewer['secret']])
        run(['docker','run','-d','--rm','--pull=never','--name',proxy,'--network','container:'+app,
             '--read-only','--cap-drop','ALL','--security-opt','no-new-privileges',
             '--mount',f'type=bind,src={proxy_binary},dst=/proxy,readonly',
             '--mount',f'type=bind,src={cert},dst=/cert.pem,readonly',
             '--mount',f'type=bind,src={key},dst=/key.pem,readonly',
             proxy_image,'/proxy','0.0.0.0:8443','http://127.0.0.1:8201','/cert.pem','/key.pem'])
        started_proxy=True
        url=f'https://{app}:8443/msgs/sms'
        if not php_call(writer_a['secret'],url):
            raise RuntimeError('observed QA SMS service rejected the trusted synthetic request: '+str(last_diagnostic))
        a=api(admin,origin,'GET',bases[0]+'/sms')['messages']
        b=api(admin,origin,'GET',bases[1]+'/sms')['messages']
        if len(a)!=2 or b or {item['To'] for item in a}!={'+15550000001','+15550000002'}:
            raise RuntimeError('observed QA service did not capture the expected isolated batch')
        print('PASS: selected SMS service source captured two recipients through verified local HTTPS',flush=True)
        for secret in ('invalid',viewer['secret']):
            if php_call(secret,url): raise RuntimeError('observed QA service accepted an invalid or viewer credential')
        if php_call(writer_a['secret'],url,trusted=False):
            raise RuntimeError('observed QA service accepted an untrusted proxy certificate')
        if len(api(admin,origin,'GET',bases[0]+'/sms')['messages'])!=2:
            raise RuntimeError('a rejected request created a capture')
        print('PASS: invalid/viewer credentials and an untrusted TLS certificate were rejected',flush=True)
        if not php_call(writer_b['secret'],url,destinations=['+15550000003']):
            raise RuntimeError('second project credential was rejected')
        if len(api(admin,origin,'GET',bases[1]+'/sms')['messages'])!=1:
            raise RuntimeError('second project capture was not isolated')
        if not php_call(writer_a['secret'],url+'?synthetic_fail_once=1'):
            raise RuntimeError('observed QA retry did not recover from a synthetic 503')
        if len(api(admin,origin,'GET',bases[0]+'/sms')['messages'])!=4:
            raise RuntimeError('retry did not produce exactly one successful batch')
        proxy_logs=run(['docker','logs',proxy])
        if (proxy_logs.stdout+proxy_logs.stderr).count('injected synthetic pre-capture 503')!=1:
            raise RuntimeError('the proxy did not record exactly one injected 503')
        print('PASS: project isolation and Laravel retry after a pre-capture 503',flush=True)
        api(admin,origin,'DELETE',bases[0]+'/tokens/'+writer_a['token']['id'],wanted=204)
        if php_call(writer_a['secret'],url): raise RuntimeError('revoked credential remained usable')
        for base in bases:
            records=api(admin,origin,'GET',base+'/sms')['messages']
            for item in records: api(admin,origin,'DELETE',base+'/sms/'+item['ID'],wanted=204)
            if api(admin,origin,'GET',base+'/sms')['messages']: raise RuntimeError('synthetic captures remain')
        print('PASS: revoked token denied and synthetic captures removed',flush=True)
        log_result=run(['docker','logs',app])
        logs=log_result.stdout+log_result.stderr
        for value in secrets_to_redact+['Synthetic code: 123456','+15550000001','+15550000002']:
            if value and value in logs: raise RuntimeError('synthetic credential or message content appeared in app logs')
        if status_hash()!=before: raise RuntimeError('real application tracked worktree state changed during the test')
        print('PASS: selected app source and local vendor were read-only; tracked worktree status unchanged',flush=True)
    finally:
        cleanup_errors=[]
        for started,name in ((started_proxy,proxy),(started_controller,controller),(started_app,app)):
            if started and run(['docker','stop','--time','5',name],check=False).returncode:
                cleanup_errors.append('container '+name)
        if created_network:
            result=run(['docker','network','rm',network],check=False)
            if result.returncode: cleanup_errors.append('isolated network')
        if cleanup_errors: raise RuntimeError('test cleanup failed for '+', '.join(cleanup_errors))
