#!/usr/bin/env python3
"""Run selected committed MIM SMS clients against a disposable local workspace.

Applications and dependencies are read-only. A request middleware replaces the
client's configured username with a synthetic value before any network request.
"""
import argparse
import base64
import hashlib
import json
import re
import secrets
import subprocess
import tempfile
import time
import urllib.parse
from pathlib import Path

ROOT = Path(__file__).resolve().parent.parent
parser = argparse.ArgumentParser(description=__doc__)
parser.add_argument('--app-repository', type=Path, action='append', required=True)
parser.add_argument('--vendor', type=Path, required=True, help='Existing Laravel vendor directory, mounted read-only')
args = parser.parse_args()
repos = [path.resolve() for path in args.app_repository]
vendor = args.vendor.resolve()
suffix = secrets.token_hex(4)
network = 'mim-devlab-mim-sms-' + suffix
app = network + '-app'
controller = network + '-control'
password = secrets.token_urlsafe(24)
secret_values = [password]
started = []
network_created = False


def run(command, data=None, timeout=30, check=True, cwd=None):
    result = subprocess.run(command, input=data, text=True, capture_output=True, timeout=timeout, cwd=cwd)
    if check and result.returncode:
        # Commands may run application source; never print their output on failure.
        detail = ''
        if 'php:8.4-cli-alpine3.23' in command:
            matches = re.findall(r'(?:Uncaught [A-Za-z_\\\\]+|Call to undefined (?:function|method) [A-Za-z_\\\\:]+|Class [A-Za-z_\\\\]+ not found|Failed opening required)', result.stderr)
            detail = ': ' + ', '.join(matches[:2]) if matches else ''
        raise RuntimeError(f'{command[0]} {command[1]} failed (exit {result.returncode}){detail}')
    return result


def repo_state(repo):
    status = subprocess.check_output(['git', 'status', '--porcelain=v1', '-z'], cwd=repo)
    path = repo / 'app/Services/Sms/MimSmsService.php'
    current = path.read_bytes() if path.exists() else b''
    return hashlib.sha256(status + b'\0' + current).hexdigest()


before = {str(repo): repo_state(repo) for repo in repos}
with tempfile.TemporaryDirectory(prefix='mim-sms-', dir=ROOT.parent) as directory:
    temp = Path(directory)
    sources = []
    for number, repo in enumerate(repos):
        commit = run(['git', 'rev-parse', '--verify', 'HEAD^{commit}'], cwd=repo).stdout.strip()
        source = temp / f'app-{number}'
        for relative in ('app/helpers.php', 'app/Services/Sms/SmsServiceInterface.php', 'app/Services/Sms/MimSmsService.php'):
            target = source / relative
            target.parent.mkdir(parents=True, exist_ok=True)
            target.write_bytes(subprocess.check_output(['git', 'show', f'{commit}:{relative}'], cwd=repo))
            target.chmod(0o600)
        blob = run(['git', 'rev-parse', f'{commit}:app/Services/Sms/MimSmsService.php'], cwd=repo).stdout.strip()
        sources.append(source / 'app')
        print(f'Selected client {number + 1}: commit {commit}, service blob {blob}', flush=True)

    envfile = temp / 'app.env'
    envfile.write_text('\n'.join([
        'MP_LOCAL_AUTH=1', f'MP_LOCAL_ADMIN_PASSWORD={password}',
        'MP_LOCAL_PUBLIC_URL=http://127.0.0.1:8025', 'MP_DATABASE=/tmp/devlab.db',
        'MP_UI_BIND_ADDR=127.0.0.1:8025', 'MP_SMTP_BIND_ADDR=127.0.0.1:1025',
        'MP_OURSMS_BIND_ADDR=127.0.0.1:8201', 'MP_DISABLE_VERSION_CHECK=1',
        'GOPROXY=off', 'GOSUMDB=off',
    ]) + '\n')
    envfile.chmod(0o600)
    control = temp / 'control.py'
    control.write_text('''import base64, http.cookiejar, json, os, sys, urllib.error, urllib.request
p=json.load(sys.stdin)
jar=http.cookiejar.LWPCookieJar('/tmp/mim-cookies.lwp')
if os.path.exists(jar.filename): jar.load(ignore_discard=True,ignore_expires=True)
class NoRedirect(urllib.request.HTTPRedirectHandler):
    def redirect_request(self,req,fp,code,msg,headers,newurl): return None
opener=urllib.request.build_opener(urllib.request.ProxyHandler({}),urllib.request.HTTPCookieProcessor(jar),NoRedirect())
body=base64.b64decode(p['body']) if p['body'] is not None else None
req=urllib.request.Request(p['url'],data=body,headers=p['headers'],method=p['method'])
try: response=opener.open(req,timeout=5)
except urllib.error.HTTPError as error: response=error
with response: result={'status':response.status,'body':base64.b64encode(response.read()).decode()}
jar.save(ignore_discard=True,ignore_expires=True)
print(json.dumps(result))
''')

    def call(path, method='GET', body=None, headers=None):
        payload = {'url': 'http://127.0.0.1:8025' + path, 'method': method,
                   'body': base64.b64encode(body).decode() if body is not None else None,
                   'headers': headers or {}}
        result = run(['docker', 'exec', '-i', controller, 'python3', '/fixture/control.py'], json.dumps(payload))
        response = json.loads(result.stdout)
        return response['status'], base64.b64decode(response['body'])

    def api(method, path, data=None, wanted=200):
        headers = {'Origin': 'http://127.0.0.1:8025'}
        body = None
        if data is not None:
            headers['Content-Type'] = 'application/json'
            body = json.dumps(data).encode()
        code, result = call(path, method, body, headers)
        if code != wanted:
            raise RuntimeError(f'{path}: HTTP {code}, expected {wanted}')
        return json.loads(result) if result and 200 <= code < 300 else None

    def client(source, token, destinations):
        payload = {'token': token, 'destinations': destinations, 'body': 'Synthetic code: 123456'}
        command = ['docker', 'run', '--rm', '-i', '--pull=never', '--network', 'container:' + app,
                   '--read-only', '--cap-drop', 'ALL', '--security-opt', 'no-new-privileges',
                   '--mount', f'type=bind,src={vendor},dst=/app/vendor,readonly',
                   '--mount', f'type=bind,src={source},dst=/app/app,readonly',
                   '--mount', f'type=bind,src={ROOT / "scripts/fixtures/mim-sms-client.php"},dst=/client.php,readonly',
                   'php:8.4-cli-alpine3.23', 'php', '-d', 'display_errors=stderr', '-d', 'error_reporting=E_ERROR', '/client.php']
        result = json.loads(run(command, json.dumps(payload), timeout=35).stdout)
        if set(result) != {'success'} or not isinstance(result['success'], bool):
            raise RuntimeError('Unexpected client result')
        return result['success']

    try:
        run(['docker', 'network', 'create', '--internal', network])
        network_created = True
        if run(['docker', 'network', 'inspect', network, '--format', '{{.Internal}}']).stdout.strip() != 'true':
            raise RuntimeError('Test network is not internal')
        command = ['docker', 'run', '-d', '--rm', '--pull=never', '--name', app, '--network', network,
                   '--env-file', str(envfile), '--mount', f'type=bind,src={ROOT},dst=/src,readonly',
                   '--mount', f'type=bind,src={ROOT.parent / "messagepit-go-mod"},dst=/go/pkg/mod,readonly',
                   '--mount', f'type=bind,src={ROOT.parent / "messagepit-go-build"},dst=/root/.cache/go-build',
                   '-w', '/src', 'golang:1.25.14', 'go', 'run', '.', '--sendgrid', '', '--twilio', '', '--webhook', '']
        run(command, timeout=60)
        started.append(app)
        run(['docker', 'run', '-d', '--rm', '--pull=never', '--name', controller,
             '--network', 'container:' + app, '--read-only', '--cap-drop', 'ALL',
             '--security-opt', 'no-new-privileges', '--tmpfs', '/tmp:rw,nosuid,size=8m,mode=1777',
             '--mount', f'type=bind,src={temp},dst=/fixture,readonly', 'golang:1.25.14', 'sleep', 'infinity'])
        started.append(controller)
        deadline = time.monotonic() + 90
        while time.monotonic() < deadline:
            try:
                if call('/readyz')[0] == 200:
                    break
            except (RuntimeError, json.JSONDecodeError):
                pass
            time.sleep(0.5)
        else:
            raise RuntimeError('Disposable workspace did not become ready')
        form = urllib.parse.urlencode({'username': 'admin', 'password': password, 'return_to': '/groups'}).encode()
        code, _ = call('/auth/login', 'POST', form, {'Origin': 'http://127.0.0.1:8025', 'Content-Type': 'application/x-www-form-urlencoded'})
        if code != 303:
            raise RuntimeError(f'Synthetic sign-in returned HTTP {code}')
        group = api('POST', '/api/v1/groups', {'name': 'Synthetic MIM SMS'}, 201)['id']
        projects = [api('POST', f'/api/v1/groups/{group}/projects', {'name': name}, 201)['id'] for name in ('A', 'B')]
        envs = [api('GET', f'/api/v1/projects/{project}/environments')['environments'][0]['id'] for project in projects]
        bases = [f'/api/v1/environments/{environment}' for environment in envs]
        writer = api('POST', bases[0] + '/tokens', {'name': 'writer', 'role': 'developer', 'ttl_seconds': 3600}, 201)
        viewer = api('POST', bases[0] + '/tokens', {'name': 'viewer', 'role': 'viewer', 'ttl_seconds': 3600}, 201)
        secret_values.extend([writer['secret'], viewer['secret']])
        for number, source in enumerate(sources):
            if not client(source, writer['secret'], ['+15550000001', '+15550000002']):
                raise RuntimeError(f'Selected client {number + 1} did not report success')
            if not client(source, writer['secret'], '+15550000004'):
                raise RuntimeError(f'Selected client {number + 1} rejected a single recipient')
            if client(source, 'synthetic-invalid', ['+15550000003']) or client(source, viewer['secret'], ['+15550000003']):
                raise RuntimeError('Invalid or viewer credential was accepted')
        captures = api('GET', bases[0] + '/sms')['messages']
        if len(captures) != len(sources) * 3 or api('GET', bases[1] + '/sms')['messages']:
            raise RuntimeError('Unexpected capture count or environment isolation failure')
        if any(item['From'] or item['Body'] != 'Synthetic code: 123456' or item['To'] not in ('+15550000001', '+15550000002', '+15550000004') for item in captures):
            raise RuntimeError('Captured fields differed from the synthetic request')
        if 'synthetic-test-user' in json.dumps(captures):
            raise RuntimeError('Ignored username appeared in captures')
        print('PASS: each selected client captured single and multiple recipients; invalid and viewer credentials failed', flush=True)
        api('DELETE', bases[0] + '/tokens/' + writer['token']['id'], wanted=204)
        if client(sources[0], writer['secret'], ['+15550000003']):
            raise RuntimeError('Revoked credential was accepted')
        for item in captures:
            api('DELETE', bases[0] + '/sms/' + item['ID'], wanted=204)
        if api('GET', bases[0] + '/sms')['messages']:
            raise RuntimeError('Synthetic captures remain')
        log_result = run(['docker', 'logs', app])
        logs = log_result.stdout + log_result.stderr
        if any(value in logs for value in secret_values + ['Synthetic code: 123456', '+15550000001', '+15550000002', 'synthetic-test-user']):
            raise RuntimeError('Synthetic content or credential appeared in application logs')
        if any(repo_state(repo) != before[str(repo)] for repo in repos):
            raise RuntimeError('Application repository status or service file changed')
        print('PASS: revocation, cleanup, safe logs and unchanged application worktrees', flush=True)
        print('LIMIT: username replaced before transmission; mounted dependencies may differ from each application lockfile', flush=True)
    finally:
        errors = []
        for name in reversed(started):
            if run(['docker', 'stop', '--time', '5', name], check=False).returncode:
                errors.append(name)
        if network_created and run(['docker', 'network', 'rm', network], check=False).returncode:
            errors.append(network)
        if errors:
            raise RuntimeError('Could not clean up: ' + ', '.join(errors))
