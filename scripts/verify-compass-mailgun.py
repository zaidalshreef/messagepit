#!/usr/bin/env python3
"""Exercise Compass and Mailgun Node clients in a disposable local workspace.

The committed TypeScript is transpiled without changing its repository. Its
environment and logging imports are stubbed; pinned client packages are mounted
read-only. Only synthetic data is sent over trusted TLS on an isolated loopback.
"""
import argparse
import base64
import email
import email.policy
import hashlib
import json
import os
import secrets
import subprocess
import tempfile
import time
import urllib.parse
from pathlib import Path

ROOT = Path(__file__).resolve().parent.parent
parser = argparse.ArgumentParser(description=__doc__)
parser.add_argument('--app-repository', type=Path, required=True)
parser.add_argument('--sdk-dir', type=Path, required=True)
parser.add_argument('--postmark-sdk-dir', type=Path, help='Optional pinned Postmark Node SDK directory')
parser.add_argument('--esbuild', type=Path, default=ROOT.parent / 'messagepit-dev-ideas-f3r1zlfe/node_modules/.bin/esbuild')
parser.add_argument('--node-image', default='node:22-bookworm-slim')
args = parser.parse_args()
repo, sdk, esbuild = args.app_repository.resolve(), args.sdk_dir.resolve(), args.esbuild.resolve()
postmark_sdk = args.postmark_sdk_dir.resolve() if args.postmark_sdk_dir else None
password = secrets.token_urlsafe(24)
app = 'mim-devlab-compass-mailgun-' + secrets.token_hex(4)
started = False
client_names = []
secret_values = [password]


def run(command, data=None, timeout=30, check=True, cwd=None):
    result = subprocess.run(command, input=data, text=True, capture_output=True, timeout=timeout, cwd=cwd)
    if check and result.returncode:
        # Source and client diagnostics can contain sensitive data; do not echo them.
        raise RuntimeError(f'{command[0]} {command[1]} failed (exit {result.returncode})')
    return result


def repo_state():
    status = subprocess.check_output(['git', 'status', '--porcelain=v1', '-z'], cwd=repo)
    current = (repo / 'api/src/mailer.ts').read_bytes()
    return hashlib.sha256(status + b'\0' + current).hexdigest()


before = repo_state()
commit = run(['git', 'rev-parse', '--verify', 'HEAD^{commit}'], cwd=repo).stdout.strip()
blob = run(['git', 'rev-parse', f'{commit}:api/src/mailer.ts'], cwd=repo).stdout.strip()
print(f'Selected Compass source: commit {commit}, mailer blob {blob}', flush=True)
for package, expected in (('nodemailer', '7.0.5'), ('nodemailer-mailgun-transport', '2.1.5'), ('mailgun.js', '8.2.2'), ('form-data', '4.0.4')):
    actual = json.loads((sdk / 'node_modules' / package / 'package.json').read_text())['version']
    if actual != expected:
        raise RuntimeError(f'Unexpected {package} version: {actual}, expected {expected}')
print('Selected client versions match the inspected application lockfile', flush=True)
if postmark_sdk:
    if json.loads((postmark_sdk / 'node_modules/postmark/package.json').read_text())['version'] != '5.1.1':
        raise RuntimeError('Unexpected Postmark Node SDK version')
    print('Postmark Node SDK version: 5.1.1', flush=True)

with tempfile.TemporaryDirectory(prefix='compass-mailgun-', dir=ROOT.parent) as directory:
    temp = Path(directory)
    source = temp / 'mailer.ts'
    source.write_bytes(subprocess.check_output(['git', 'show', f'{commit}:api/src/mailer.ts'], cwd=repo))
    source.chmod(0o600)
    appdir = temp / 'app'
    (appdir / 'logger').mkdir(parents=True)
    (appdir / 'utils').mkdir()
    (appdir / 'node_modules/@directus/env').mkdir(parents=True)
    (appdir / 'package.json').write_text('{"type":"module"}')
    (appdir / 'logger/index.js').write_text('export function useLogger() { return { warn() {} }; }\n')
    (appdir / 'utils/get-config-from-env.js').write_text('export function getConfigFromEnv() { return {}; }\n')
    (appdir / 'node_modules/@directus/env/package.json').write_text('{"type":"module","exports":"./index.js"}')
    (appdir / 'node_modules/@directus/env/index.js').write_text('export function useEnv() { return process.env; }\n')
    for package in ('nodemailer', 'nodemailer-mailgun-transport'):
        os.symlink('/sdk/node_modules/' + package, appdir / 'node_modules' / package)
    run([str(esbuild), str(source), '--loader:.ts=ts', '--format=esm', '--platform=node', '--target=node22', f'--outfile={appdir / "mailer.mjs"}', '--log-level=error'])

    openssl = temp / 'openssl.cnf'
    openssl.write_text('''[req]\ndistinguished_name=dn\nx509_extensions=ext\nprompt=no\n[dn]\nCN=127.0.0.1\n[ext]\nsubjectAltName=IP:127.0.0.1\nbasicConstraints=critical,CA:TRUE\nkeyUsage=critical,digitalSignature,keyEncipherment,keyCertSign\nextendedKeyUsage=serverAuth\n''')
    cert, key = temp / 'cert.pem', temp / 'key.pem'
    run(['openssl', 'req', '-x509', '-newkey', 'rsa:2048', '-nodes', '-days', '1', '-config', str(openssl), '-keyout', str(key), '-out', str(cert)])
    key.chmod(0o600)
    envfile = temp / 'app.env'
    envfile.write_text('\n'.join([
        'MP_LOCAL_AUTH=1', f'MP_LOCAL_ADMIN_PASSWORD={password}', 'MP_LOCAL_PUBLIC_URL=http://127.0.0.1:8025',
        'MP_DATABASE=/tmp/devlab.db', 'MP_UI_BIND_ADDR=127.0.0.1:8025', 'MP_SMTP_BIND_ADDR=127.0.0.1:1025',
        'MP_SENDGRID_BIND_ADDR=127.0.0.1:443', 'MP_CAPTURE_TLS_CERT=/fixture/cert.pem',
        'MP_CAPTURE_TLS_KEY=/fixture/key.pem', 'MP_DISABLE_VERSION_CHECK=1', 'GOPROXY=off', 'GOSUMDB=off',
    ]) + '\n')
    envfile.chmod(0o600)
    (temp / 'control.py').write_text('''import base64, http.cookiejar, json, os, sys, urllib.error, urllib.request
p=json.load(sys.stdin)
jar=http.cookiejar.LWPCookieJar('/tmp/compass-cookies.lwp')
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
        result = run(['docker', 'exec', '-i', app, 'python3', '/fixture/control.py'], json.dumps(payload))
        response = json.loads(result.stdout)
        return response['status'], base64.b64decode(response['body'])

    def api(method, path, data=None, wanted=200):
        headers = {'Origin': 'http://127.0.0.1:8025'}
        body = None
        if data is not None:
            headers['Content-Type'] = 'application/json'
            body = json.dumps(data).encode()
        status, result = call(path, method, body, headers)
        if status != wanted:
            raise RuntimeError(f'{path}: HTTP {status}, expected {wanted}')
        return json.loads(result) if result and 200 <= status < 300 else None

    def client(token, trusted=True, kind='compass'):
        name = app + '-client-' + str(len(client_names))
        client_names.append(name)
        fixtures = {'compass': 'compass-mailgun-client.cjs', 'mime': 'mailgun-mime-client.cjs', 'variables': 'mailgun-variables-client.cjs', 'postmark': 'postmark-client.cjs'}
        fixture = fixtures[kind]
        client_sdk = postmark_sdk if kind == 'postmark' else sdk
        command = ['docker', 'run', '--rm', '-i', '--pull=never', '--name', name, '--network', 'container:' + app,
                   '--read-only', '--cap-drop', 'ALL', '--security-opt', 'no-new-privileges',
                   '--mount', f'type=bind,src={client_sdk},dst=/sdk,readonly',
                   '--mount', f'type=bind,src={temp},dst=/fixture,readonly',
                   '--mount', f'type=bind,src={ROOT / "scripts/fixtures" / fixture},dst=/client.cjs,readonly']
        if trusted:
            command.extend(['--env', 'NODE_EXTRA_CA_CERTS=/fixture/cert.pem'])
        command.extend([args.node_image, 'node', '/client.cjs'])
        result = json.loads(run(command, json.dumps({'token': token}), timeout=45).stdout)
        if not isinstance(result.get('success'), bool):
            raise RuntimeError('Unexpected synthetic client response')
        return result

    try:
        run(['docker', 'run', '-d', '--pull=never', '--name', app, '--network', 'none',
             '--read-only', '--tmpfs', '/tmp:rw,exec,nosuid,size=256m,mode=1777', '--env-file', str(envfile),
             '--mount', f'type=bind,src={ROOT},dst=/src,readonly',
             '--mount', f'type=bind,src={ROOT.parent / "messagepit-go-mod"},dst=/go/pkg/mod,readonly',
             '--mount', f'type=bind,src={ROOT.parent / "messagepit-go-build"},dst=/root/.cache/go-build',
             '--mount', f'type=bind,src={temp},dst=/fixture,readonly', '-w', '/src', 'golang:1.25.14',
             'go', 'run', '.', '--twilio', '', '--oursms', '', '--webhook', ''], timeout=60)
        started = True
        if run(['docker', 'inspect', app, '--format', '{{.HostConfig.NetworkMode}}']).stdout.strip() != 'none':
            raise RuntimeError('Application is not in a network-disabled namespace')
        deadline = time.monotonic() + 90
        while time.monotonic() < deadline:
            running = run(['docker', 'inspect', app, '--format', '{{.State.Running}}'], check=False)
            if running.returncode or running.stdout.strip() != 'true':
                logs = run(['docker', 'logs', app], check=False)
                detail = (logs.stdout + logs.stderr)[-600:]
                for secret in secret_values:
                    detail = detail.replace(secret, '[redacted]')
                raise RuntimeError('Disposable workspace exited before readiness: ' + detail)
            try:
                if call('/readyz')[0] == 200:
                    break
            except (RuntimeError, json.JSONDecodeError):
                pass
            time.sleep(0.5)
        else:
            raise RuntimeError('Disposable workspace did not become ready')
        form = urllib.parse.urlencode({'username': 'admin', 'password': password, 'return_to': '/groups'}).encode()
        status, _ = call('/auth/login', 'POST', form, {'Origin': 'http://127.0.0.1:8025', 'Content-Type': 'application/x-www-form-urlencoded'})
        if status != 303:
            raise RuntimeError(f'Synthetic sign-in returned HTTP {status}')
        group = api('POST', '/api/v1/groups', {'name': 'Synthetic Compass Mailgun'}, 201)['id']
        projects = [api('POST', f'/api/v1/groups/{group}/projects', {'name': name}, 201)['id'] for name in ('A', 'B')]
        envs = [api('GET', f'/api/v1/projects/{project}/environments')['environments'][0]['id'] for project in projects]
        bases = [f'/api/v1/environments/{environment}' for environment in envs]
        writer = api('POST', bases[0] + '/tokens', {'name': 'writer', 'role': 'developer', 'ttl_seconds': 3600}, 201)
        viewer = api('POST', bases[0] + '/tokens', {'name': 'viewer', 'role': 'viewer', 'ttl_seconds': 3600}, 201)
        secret_values.extend([writer['secret'], viewer['secret']])
        result = client(writer['secret'])
        if not result['success'] or not isinstance(result.get('messageId'), str):
            raise RuntimeError('Selected Compass client did not report success')
        captures = api('GET', bases[0] + '/messages')['messages']
        if len(captures) != 1 or api('GET', bases[1] + '/messages')['messages']:
            raise RuntimeError('Capture count or environment isolation failed')
        record_id = captures[0]['ID']
        record = api('GET', bases[0] + '/messages/' + record_id)
        if record['MessageID'] != result['messageId'].strip('<>') or record['Subject'] != 'Synthetic Compass Mailgun' or len(record['To']) != 2 or len(record['Cc']) != 1 or len(record['Bcc']) != 1 or len(record['ReplyTo']) != 1:
            raise RuntimeError('Captured message metadata changed')
        if 'Synthetic text\nمرحبا' not in record['Text'] or 'cid:logo-1' not in record['HTML'] or len(record['Attachments']) != 1 or len(record['Inline']) != 1 or record['Inline'][0]['ContentID'] != 'logo-1':
            raise RuntimeError('Captured content or attachment metadata changed')
        for part, expected in ((record['Attachments'][0], bytes([0, 1, 2, 254, 255])), (record['Inline'][0], bytes([137, 80, 78, 71, 13, 10, 26, 10, 1]))):
            path = bases[0] + '/messages/' + record_id + '/part/' + urllib.parse.quote(part['PartID'], safe='')
            code, body = call(path)
            if code != 200 or body != expected:
                raise RuntimeError('Attachment bytes were not preserved')
        code, raw = call(bases[0] + '/messages/' + record_id + '/raw')
        if code != 200 or b'blind@example.test' in raw or writer['secret'].encode() in raw:
            raise RuntimeError('Raw MIME exposed a blind recipient or credential')
        print('PASS: selected Compass factory captured recipients, bodies and attachments through trusted local HTTPS', flush=True)
        for secret, trusted in (('synthetic-invalid', True), (viewer['secret'], True), (writer['secret'], False)):
            if client(secret, trusted)['success']:
                raise RuntimeError('Invalid credential, viewer or untrusted certificate was accepted')
        if len(api('GET', bases[0] + '/messages')['messages']) != 1:
            raise RuntimeError('A rejected request created a capture')
        mime_result = client(writer['secret'], kind='mime')
        if not mime_result['success'] or mime_result.get('messageId') != '<sdk-mime@example.test>':
            raise RuntimeError('Mailgun Node SDK MIME submission failed')
        captures = api('GET', bases[0] + '/messages')['messages']
        mime_items = [item for item in captures if item['ID'] != record_id]
        if len(mime_items) != 1 or api('GET', bases[1] + '/messages')['messages']:
            raise RuntimeError('SDK MIME capture count or isolation failed')
        mime_id = mime_items[0]['ID']
        mime_record = api('GET', bases[0] + '/messages/' + mime_id)
        if mime_record['MessageID'] != 'sdk-mime@example.test' or mime_record['Subject'] != 'Synthetic SDK MIME' or len(mime_record['Bcc']) != 1 or mime_record.get('ReplyTo', [{}])[0].get('Address') != 'reply@example.test' or 'Synthetic MIME body مرحبا' not in mime_record['Text']:
            raise RuntimeError('SDK MIME data or blind recipient was not preserved')
        if set(mime_record.get('Tags', [])) != {'sdk-mime-qa', 'sdk-mime-مرحبا'}:
            raise RuntimeError('SDK MIME application tags were not preserved')
        mime_tag_query = urllib.parse.urlencode({'tag': 'sdk-mime-مرحبا'})
        mime_tag_items = api('GET', bases[0] + '/messages-by-tag?' + mime_tag_query)['messages']
        if len(mime_tag_items) != 1 or mime_tag_items[0]['ID'] != mime_id or api('GET', bases[1] + '/messages-by-tag?' + mime_tag_query)['messages']:
            raise RuntimeError('SDK MIME tag filtering or isolation failed')
        code, mime_raw = call(bases[0] + '/messages/' + mime_id + '/raw')
        if code != 200 or b'blind@example.test' in mime_raw or b'sdk-mime-qa' in mime_raw or writer['secret'].encode() in mime_raw:
            raise RuntimeError('SDK MIME raw data exposed a blind recipient, application tag or credential')
        mime_headers = api('GET', bases[0] + '/messages/' + mime_id + '/headers')
        if mime_headers.get('X-Synthetic') != ['mime-form', 'mime-original'] or call(bases[1] + '/messages/' + mime_id + '/headers')[0] != 404:
            raise RuntimeError('SDK MIME custom headers or environment isolation failed')
        if client(viewer['secret'], kind='mime')['success']:
            raise RuntimeError('SDK MIME accepted a viewer credential')
        api('DELETE', bases[0] + '/messages/' + mime_id, wanted=204)
        print('PASS: Mailgun Node SDK submitted prebuilt MIME with scoped blind-recipient capture', flush=True)
        variable_result = client(writer['secret'], kind='variables')
        if not variable_result['success'] or not variable_result.get('messageId'):
            raise RuntimeError('Mailgun Node SDK variable submission failed')
        captures = api('GET', bases[0] + '/messages')['messages']
        variable_items = [item for item in captures if item['ID'] != record_id]
        if len(variable_items) != 1 or api('GET', bases[1] + '/messages')['messages']:
            raise RuntimeError('SDK variable capture count or isolation failed')
        variable_id = variable_items[0]['ID']
        variable_record = api('GET', bases[0] + '/messages/' + variable_id)
        expected_variables = {'case-id': 'sdk-mailgun-variable', 'language': 'مرحبا 😀'}
        if variable_record.get('CaptureMetadata') != expected_variables:
            raise RuntimeError('Mailgun SDK variables were not preserved')
        if set(variable_record.get('Tags', [])) != {'sdk-variable-qa', 'sdk-variable-مرحبا'}:
            raise RuntimeError('SDK multipart application tags were not preserved')
        variable_tag_query = urllib.parse.urlencode({'tag': 'sdk-variable-مرحبا'})
        variable_tag_items = api('GET', bases[0] + '/messages-by-tag?' + variable_tag_query)['messages']
        if len(variable_tag_items) != 1 or variable_tag_items[0]['ID'] != variable_id or api('GET', bases[1] + '/messages-by-tag?' + variable_tag_query)['messages']:
            raise RuntimeError('SDK multipart tag filtering or isolation failed')
        variable_headers = api('GET', bases[0] + '/messages/' + variable_id + '/headers')
        if variable_headers.get('X-Sdk-Trace') != ['sdk-custom-header'] or variable_headers.get('List-Unsubscribe') != ['<mailto:unsubscribe@example.test>']:
            raise RuntimeError('Mailgun SDK custom headers were not preserved')
        code, variable_raw = call(bases[0] + '/messages/' + variable_id + '/raw')
        raw_message = email.message_from_bytes(variable_raw, policy=email.policy.default)
        if code != 200 or b'sdk-variable-qa' in variable_raw or json.loads(raw_message.get('X-Mailgun-Variables', '{}')) != expected_variables:
            raise RuntimeError('Mailgun SDK variables were not visible in the raw MIME header')
        if len(api('GET', bases[0] + '/messages?query=sdk-mailgun-variable')['messages']) != 1 or api('GET', bases[1] + '/messages?query=sdk-mailgun-variable')['messages']:
            raise RuntimeError('Mailgun SDK variable search or isolation failed')
        if client(viewer['secret'], kind='variables')['success']:
            raise RuntimeError('SDK variables accepted a viewer credential')
        api('DELETE', bases[0] + '/messages/' + variable_id, wanted=204)
        print('PASS: Mailgun Node SDK variables and custom headers in scoped metadata, search and raw MIME', flush=True)
        if postmark_sdk:
            postmark_result = client(writer['secret'], kind='postmark')
            if not postmark_result['success'] or postmark_result['single']['ErrorCode'] != 0:
                raise RuntimeError('Postmark SDK single submission failed')
            batch_results = postmark_result.get('batch', [])
            if len(batch_results) != 3 or batch_results[0]['ErrorCode'] != 0 or batch_results[1]['ErrorCode'] == 0 or batch_results[2]['ErrorCode'] != 0:
                raise RuntimeError('Postmark SDK batch results did not preserve partial failures')
            captures = api('GET', bases[0] + '/messages')['messages']
            postmark_items = [item for item in captures if item['ID'] != record_id]
            if len(postmark_items) != 3 or api('GET', bases[1] + '/messages')['messages']:
                raise RuntimeError('Postmark capture count or isolation failed')
            tag_query = urllib.parse.urlencode({'tag': 'sdk-tag-مرحبا / <literal>', 'limit': 50})
            if len(api('GET', bases[0] + '/messages-by-tag?' + tag_query)['messages']) != 3 or api('GET', bases[1] + '/messages-by-tag?' + tag_query)['messages']:
                raise RuntimeError('Postmark SDK tag filtering or isolation failed')
            for item in postmark_items:
                stored = api('GET', bases[0] + '/messages/' + item['ID'])
                if len(stored['Bcc']) != 1 or len(stored['Attachments']) != 1 or 'Synthetic Postmark body مرحبا' not in stored['Text']:
                    raise RuntimeError('Postmark SDK data, attachment or Bcc was not preserved')
                if stored.get('CaptureMetadata') != {'scenario': 'sdk-metadata-check', 'client-id': 'synthetic-user'}:
                    raise RuntimeError('Postmark SDK metadata was not preserved')
                if stored.get('Tags') != ['sdk-tag-مرحبا / <literal>']:
                    raise RuntimeError('Postmark SDK tag was not preserved')
                code, raw = call(bases[0] + '/messages/' + item['ID'] + '/raw')
                if code != 200 or b'blind@example.test' in raw or b'sdk-metadata-check' in raw or 'sdk-tag-مرحبا'.encode() in raw or writer['secret'].encode() in raw:
                    raise RuntimeError('Postmark raw message exposed capture metadata, a blind recipient or credential')
                part_path = bases[0] + '/messages/' + item['ID'] + '/part/' + urllib.parse.quote(stored['Attachments'][0]['PartID'], safe='')
                if call(part_path) != (200, bytes([0, 1, 2, 254, 255])):
                    raise RuntimeError('Postmark SDK attachment bytes changed')
                api('DELETE', bases[0] + '/messages/' + item['ID'], wanted=204)
            if client(viewer['secret'], kind='postmark')['success']:
                raise RuntimeError('Postmark SDK accepted a viewer credential')
            print('PASS: Postmark Node SDK single and mixed-result batch capture, metadata, tags, attachment and scope', flush=True)
        api('DELETE', bases[0] + '/tokens/' + writer['token']['id'], wanted=204)
        if client(writer['secret'])['success']:
            raise RuntimeError('Revoked credential was accepted')
        if client(writer['secret'], kind='mime')['success']:
            raise RuntimeError('SDK MIME accepted a revoked credential')
        if client(writer['secret'], kind='variables')['success']:
            raise RuntimeError('SDK variables accepted a revoked credential')
        if postmark_sdk and client(writer['secret'], kind='postmark')['success']:
            raise RuntimeError('Postmark SDK accepted a revoked credential')
        api('DELETE', bases[0] + '/messages/' + record_id, wanted=204)
        if api('GET', bases[0] + '/messages')['messages']:
            raise RuntimeError('Synthetic capture remains')
        logs = run(['docker', 'logs', app])
        if any(value in logs.stdout + logs.stderr for value in secret_values + ['Synthetic text', 'Synthetic Postmark body', 'sdk-metadata-check', 'sdk-tag-مرحبا', 'synthetic-user', 'sdk-mailgun-variable', 'sdk-mime-qa', 'sdk-variable-qa', 'sdk-custom-header', 'blind@example.test', 'sender@example.test']):
            raise RuntimeError('Synthetic content or credential appeared in application logs')
        if repo_state() != before:
            raise RuntimeError('Compass worktree status or selected mailer file changed')
        print('PASS: invalid/viewer/revoked credentials, untrusted TLS, cleanup and unchanged Compass source', flush=True)
        print('LIMIT: environment/logger imports are stubs; this is not the complete Compass deployment', flush=True)
    finally:
        cleanup_errors = []
        for name in client_names:
            if run(['docker', 'inspect', name], check=False).returncode == 0 and run(['docker', 'stop', '--time', '5', name], check=False).returncode:
                cleanup_errors.append(name)
        if started:
            if run(['docker', 'stop', '--time', '5', app], check=False).returncode:
                cleanup_errors.append(app)
            elif run(['docker', 'container', 'rm', app], check=False).returncode:
                cleanup_errors.append(app)
        if cleanup_errors:
            raise RuntimeError('Could not clean up: ' + ', '.join(cleanup_errors))
