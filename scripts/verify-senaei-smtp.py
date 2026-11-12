#!/usr/bin/env python3
"""Test an unchanged Laravel source snapshot against a source-mounted DevLab.

Only synthetic data is used. The application source and vendor directory are
read-only; its configuration cache, queue database and logs are temporary.
"""

import argparse
import base64
import hashlib
import json
import secrets
import signal
import sqlite3
import subprocess
import tarfile
import tempfile
import time
import urllib.parse
from pathlib import Path


ROOT = Path(__file__).resolve().parents[1]
ORIGIN = 'http://127.0.0.1:8025'
REDACT = []


def redact(text):
    for value in REDACT:
        text = text.replace(value, '[redacted]')
    return text


def run(args, *, input_text=None, timeout=60, check=True, stdout=None):
    result = subprocess.run(args, input=input_text, text=True, stdout=stdout or subprocess.PIPE,
                            stderr=subprocess.PIPE, timeout=timeout)
    if check and result.returncode:
        detail = redact((result.stderr or '')[-1600:])
        raise RuntimeError(f'{args[0]} {args[1]} failed ({result.returncode}): {detail}')
    return result


def git(repo, *args):
    return run(['git', '-C', str(repo), *args]).stdout.strip()


def tracked_status(repo):
    status = subprocess.check_output(['git', '-C', str(repo), 'status', '--porcelain=v1',
                                      '-z', '--untracked-files=no'])
    return hashlib.sha256(status).hexdigest()


def sha256(path):
    return hashlib.sha256(path.read_bytes()).hexdigest()


def write_env(path, values):
    path.write_text(''.join(f'{key}={value}\n' for key, value in values.items()))
    path.chmod(0o600)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--app-repository', type=Path, required=True)
    parser.add_argument('--source-ref', required=True)
    parser.add_argument('--vendor-directory', type=Path, required=True)
    parser.add_argument('--without-config-cache', action='store_true',
                        help='Test runtime settings without creating a Laravel configuration cache')
    parser.add_argument('--php-image', default='php:8.4-cli-alpine3.23')
    parser.add_argument('--tools-image', default='mim-devlab-tools:go1.25-jq')
    parser.add_argument('--go-mod-cache', type=Path, default=ROOT.parent / 'messagepit-go-mod')
    parser.add_argument('--go-build-cache', type=Path, default=ROOT.parent / 'messagepit-go-build')
    args = parser.parse_args()

    repo = args.app_repository.resolve(strict=True)
    vendor = args.vendor_directory.resolve(strict=True)
    mod_cache = args.go_mod_cache.resolve(strict=True)
    build_cache = args.go_build_cache.resolve(strict=True)
    commit = git(repo, 'rev-parse', '--verify', '--end-of-options', f'{args.source_ref}^{{commit}}')
    before_status = tracked_status(repo)
    vendor_metadata = vendor / 'composer/installed.json'
    before_vendor = sha256(vendor_metadata)
    devlab_commit = git(ROOT, 'rev-parse', 'HEAD')
    print(f'DevLab source: {devlab_commit}; selected application source: {commit}', flush=True)
    print('Laravel configuration: ' + ('uncached' if args.without_config_cache else 'cached'), flush=True)
    print('Mail configuration blob: ' + git(repo, 'rev-parse', f'{commit}:config/mail.php'), flush=True)
    for image in (args.php_image, args.tools_image):
        print(f'{image}: ' + run(['docker', 'image', 'inspect', '--format', '{{.Id}}', image]).stdout.strip(),
              flush=True)

    suffix = secrets.token_hex(4)
    label = 'devlab.senaei-smtp-run=' + suffix
    network = 'devlab-senaei-smtp-' + suffix
    devlab = 'devlab-senaei-smtp-app-' + suffix
    worker_a = 'devlab-senaei-smtp-worker-a-' + suffix
    worker_b = 'devlab-senaei-smtp-worker-b-' + suffix
    open_devlab = 'devlab-senaei-smtp-open-' + suffix
    resources = set()
    network_created = False
    password = secrets.token_urlsafe(24)
    REDACT.append(password)
    print('Isolated test run: ' + suffix, flush=True)

    def interrupt(_signum, _frame):
        raise KeyboardInterrupt()

    signal.signal(signal.SIGTERM, interrupt)
    with tempfile.TemporaryDirectory(prefix='devlab-senaei-smtp-', dir=ROOT.parent) as directory:
        temp = Path(directory)
        source, cache, storage, state = [temp / name for name in ('source', 'cache', 'storage', 'state')]
        for path in (source, cache, state, storage / 'framework/cache/data',
                     storage / 'framework/sessions', storage / 'framework/views', storage / 'logs'):
            path.mkdir(parents=True, exist_ok=True)

        archive = temp / 'source.tar'
        with archive.open('wb') as output:
            run(['git', '-C', str(repo), 'archive', commit], stdout=output)
        with tarfile.open(archive) as bundle:
            bundle.extractall(source, filter='data')
        archive.unlink()
        (source / 'vendor').mkdir(exist_ok=True)

        lock = json.loads((source / 'composer.lock').read_text())
        installed = json.loads(vendor_metadata.read_text())
        installed = installed['packages'] if isinstance(installed, dict) else installed
        versions = {item['name']: item['version'] for item in installed}
        required_names = {item['name'] for item in lock['packages']}
        all_locked_names = required_names | {item['name'] for item in lock.get('packages-dev', [])}
        extras = versions.keys() - required_names
        outside_lock = versions.keys() - all_locked_names
        missing = [item['name'] for item in lock['packages'] if item['name'] not in versions]
        mismatch = [item for item in lock['packages']
                    if item['name'] in versions and item['version'] != versions[item['name']]]
        print(f'Locked production dependencies: {len(lock["packages"])}; '
              f'missing: {len(missing)}; version mismatches: {len(mismatch)}; '
              f'extra installed packages: {len(extras)} ({len(outside_lock)} outside the lock)', flush=True)
        if missing:
            raise RuntimeError('the selected vendor directory lacks locked production packages')
        if mismatch:
            print('Mismatched packages: ' + ', '.join(
                f'{item["name"]} (lock {item["version"]}, local {versions[item["name"]]})'
                for item in mismatch), flush=True)

        config = temp / 'openssl.cnf'
        cert, key = temp / 'cert.pem', temp / 'key.pem'
        config.write_text('[req]\ndistinguished_name=dn\nx509_extensions=ext\nprompt=no\n'
                          '[dn]\nCN=devlab\n[ext]\nsubjectAltName=DNS:devlab\n'
                          'basicConstraints=critical,CA:TRUE\n'
                          'keyUsage=critical,digitalSignature,keyCertSign,keyEncipherment\n'
                          'extendedKeyUsage=serverAuth\n')
        run(['openssl', 'req', '-x509', '-newkey', 'rsa:2048', '-nodes', '-days', '1',
             '-config', str(config), '-keyout', str(key), '-out', str(cert)])
        key.chmod(0o644)  # Synthetic key in an owner-only temporary directory.

        database = state / 'queue.sqlite'
        with sqlite3.connect(database) as db:
            db.executescript('''
                CREATE TABLE jobs (id INTEGER PRIMARY KEY AUTOINCREMENT, queue TEXT NOT NULL,
                    payload TEXT NOT NULL, attempts INTEGER NOT NULL, reserved_at INTEGER,
                    available_at INTEGER NOT NULL, created_at INTEGER NOT NULL);
                CREATE TABLE failed_jobs (id INTEGER PRIMARY KEY AUTOINCREMENT, uuid TEXT UNIQUE NOT NULL,
                    connection TEXT NOT NULL, queue TEXT NOT NULL, payload TEXT NOT NULL,
                    exception TEXT NOT NULL, failed_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP NOT NULL);
            ''')

        control = temp / 'control.py'
        control.write_text('''import base64, http.cookiejar, json, os, sys, urllib.error, urllib.request
request = json.load(sys.stdin)
jar = http.cookiejar.LWPCookieJar('/tmp/control-cookies')
if os.path.exists(jar.filename): jar.load(ignore_discard=True, ignore_expires=True)
class NoRedirect(urllib.request.HTTPRedirectHandler):
    def redirect_request(self, request, fp, code, msg, headers, newurl): return None
opener = urllib.request.build_opener(urllib.request.ProxyHandler({}), urllib.request.HTTPCookieProcessor(jar), NoRedirect())
body = base64.b64decode(request['body']) if request['body'] is not None else None
req = urllib.request.Request(request['url'], data=body, headers=request['headers'], method=request['method'])
try: response = opener.open(req, timeout=5)
except urllib.error.HTTPError as error: response = error
with response: result = {'status': response.status, 'body': base64.b64encode(response.read()).decode()}
jar.save(ignore_discard=True, ignore_expires=True)
print(json.dumps(result))
''')
        devlab_env = temp / 'devlab.env'
        write_env(devlab_env, {
            'MP_LOCAL_AUTH': '1', 'MP_LOCAL_ADMIN_PASSWORD': password,
            'MP_LOCAL_PUBLIC_URL': ORIGIN, 'MP_DATABASE': '/tmp/devlab.db',
            'MP_UI_BIND_ADDR': '127.0.0.1:8025', 'MP_SMTP_BIND_ADDR': '0.0.0.0:1025',
            'MP_SMTP_TLS_CERT': '/fixture/cert.pem', 'MP_SMTP_TLS_KEY': '/fixture/key.pem',
            'MP_SMTP_REQUIRE_STARTTLS': '1', 'MP_DISABLE_VERSION_CHECK': '1',
            'GOPROXY': 'off', 'GOSUMDB': 'off',
        })

        def call(path, method='GET', data=None, expected=200, form=False, target=devlab):
            headers = {'Origin': ORIGIN}
            body = None
            if data is not None:
                if form:
                    body = urllib.parse.urlencode(data).encode()
                    headers['Content-Type'] = 'application/x-www-form-urlencoded'
                else:
                    body = json.dumps(data).encode()
                    headers['Content-Type'] = 'application/json'
            request = {'url': ORIGIN + path, 'method': method, 'headers': headers,
                       'body': base64.b64encode(body).decode() if body is not None else None}
            result = run(['docker', 'exec', '-i', target, 'python3', '/fixture/control.py'],
                         input_text=json.dumps(request), timeout=10)
            response = json.loads(result.stdout)
            if response['status'] != expected:
                raise RuntimeError(f'{path}: HTTP {response["status"]}, expected {expected}')
            body = base64.b64decode(response['body'])
            return json.loads(body) if body and 200 <= expected < 300 else None

        def laravel_env(path, username=None, secret=None, url=None, host='devlab'):
            values = {
                'APP_ENV': 'testing', 'APP_DEBUG': 'false', 'APP_URL': 'http://localhost',
                'APP_KEY': 'base64:MDEyMzQ1Njc4OWFiY2RlZjAxMjM0NTY3ODlhYmNkZWY=',
                'DB_CONNECTION': 'sqlite', 'DB_DATABASE': '/state/queue.sqlite',
                'QUEUE_CONNECTION': 'database', 'CACHE_STORE': 'array', 'SESSION_DRIVER': 'array',
                'OTEL_SDK_DISABLED': 'true', 'LOG_CHANNEL': 'stderr',
                'MAIL_MAILER': 'smtp', 'MAIL_HOST': host, 'MAIL_PORT': '1025',
                'MAIL_ENCRYPTION': 'tls',
                'HTTP_PROXY': '', 'HTTPS_PROXY': '', 'ALL_PROXY': '',
                'http_proxy': '', 'https_proxy': '', 'all_proxy': '',
            }
            if username is not None:
                values['MAIL_USERNAME'] = username
                values['MAIL_PASSWORD'] = secret
            if url is not None:
                values['MAIL_URL'] = url
            write_env(path, values)

        def php_command(envfile, command, trusted=True, name=None, detach=False, check=True):
            name = name or ('devlab-senaei-smtp-job-' + suffix + '-' + secrets.token_hex(4))
            flags = ['-d', '--rm'] if detach else ['--rm']
            cmd = ['docker', 'run', *flags, '--pull=never', '--name', name, '--label', label,
                   '--network', network, '--read-only', '--tmpfs', '/tmp:rw,nosuid,size=64m',
                   '--mount', f'type=bind,src={source},dst=/app,readonly',
                   '--mount', f'type=bind,src={vendor},dst=/app/vendor,readonly',
                   '--mount', f'type=bind,src={cache},dst=/app/bootstrap/cache',
                   '--mount', f'type=bind,src={storage},dst=/app/storage',
                   '--mount', f'type=bind,src={state},dst=/state',
                   '--mount', f'type=bind,src={temp},dst=/fixture,readonly',
                   '--mount', f'type=bind,src={ROOT / "scripts/fixtures/senaei-smtp-client.php"},dst=/client.php,readonly',
                   '--env-file', str(envfile), '-w', '/app', args.php_image,
                   'php', '-d', 'error_reporting=E_ERROR']
            if trusted:
                cmd += ['-d', 'openssl.cafile=/fixture/cert.pem']
            resources.add(name)
            try:
                result = run(cmd + command, timeout=90, check=check)
                if not detach:
                    resources.discard(name)
                return result
            except BaseException:
                if not detach:
                    run(['docker', 'rm', '-f', name], check=False, timeout=15)
                    resources.discard(name)
                raise

        def configure(envfile):
            if args.without_config_cache:
                if (cache / 'config.php').exists():
                    raise RuntimeError('uncached mode found an unexpected Laravel configuration cache')
            else:
                php_command(envfile, ['artisan', 'config:cache', '--no-ansi', '--no-interaction'])

        try:
            network_created = True
            run(['docker', 'network', 'create', '--internal', '--label', label, network])
            if run(['docker', 'network', 'inspect', '--format', '{{.Internal}}', network]).stdout.strip() != 'true':
                raise RuntimeError('test network is not internal')
            resources.add(devlab)
            run(['docker', 'run', '-d', '--rm', '--pull=never', '--name', devlab, '--label', label,
                 '--network', network, '--network-alias', 'devlab',
                 '--mount', f'type=bind,src={ROOT},dst=/src,readonly',
                 '--mount', f'type=bind,src={mod_cache},dst=/go/pkg/mod,readonly',
                 '--mount', f'type=bind,src={build_cache},dst=/root/.cache/go-build',
                 '--mount', f'type=bind,src={temp},dst=/fixture,readonly',
                 '--env-file', str(devlab_env), '-w', '/src', args.tools_image,
                 'go', 'run', '.', '--sendgrid', '', '--twilio', '', '--oursms', '', '--webhook', ''])
            deadline = time.monotonic() + 45
            while True:
                try:
                    call('/readyz')
                    break
                except (RuntimeError, subprocess.SubprocessError):
                    if time.monotonic() >= deadline:
                        raise RuntimeError('DevLab did not become ready')
                    time.sleep(.25)

            call('/auth/login', 'POST', {'username': 'admin', 'password': password,
                                        'return_to': '/groups'}, 303, form=True)
            group = call('/api/v1/groups', 'POST', {'name': 'Laravel SMTP'}, 201)['id']
            bases, credentials = [], []
            for label in ('A', 'B'):
                project = call(f'/api/v1/groups/{group}/projects', 'POST', {'name': label}, 201)['id']
                env = call(f'/api/v1/projects/{project}/environments')['environments'][0]['id']
                base = f'/api/v1/environments/{env}'
                token = call(base + '/tokens', 'POST',
                             {'name': 'Laravel ' + label, 'role': 'developer', 'ttl_seconds': 3600}, 201)
                REDACT.append(token['secret'])
                bases.append(base)
                credentials.append(('mpt_' + token['token']['id'], token['secret'], token['token']['id']))

            env_a, env_b = temp / 'laravel-a.env', temp / 'laravel-b.env'
            env_empty_url = temp / 'laravel-empty-url.env'
            laravel_env(env_a, *credentials[0][:2])
            laravel_env(env_empty_url, *credentials[0][:2], url='')
            url_b = ('smtp://' + urllib.parse.quote(credentials[1][0], safe='') + ':' +
                     urllib.parse.quote(credentials[1][1], safe='') + '@devlab:1025?require_tls=1')
            REDACT.append(url_b)
            laravel_env(env_b, *credentials[0][:2], url=url_b)

            configure(env_empty_url)
            empty_url = php_command(env_empty_url, ['/client.php', 'send', 'empty-url'], check=False)
            if empty_url.returncode == 0 or 'invalid-transport' not in empty_url.stderr:
                raise RuntimeError('empty MAIL_URL did not produce the expected invalid transport result')
            if any(call(base + '/messages')['messages'] for base in bases):
                raise RuntimeError('an invalid MAIL_URL created a capture')
            print('PASS: explicitly empty MAIL_URL produced an invalid transport without a capture', flush=True)

            configure(env_a)
            rejected = php_command(env_a, ['/client.php', 'send', 'untrusted-certificate'],
                                   trusted=False, check=False)
            if rejected.returncode == 0 or 'untrusted-certificate' not in rejected.stderr:
                raise RuntimeError('Laravel did not reject the untrusted SMTP certificate as expected: '
                                   + redact(rejected.stderr[-400:]))
            if any(call(base + '/messages')['messages'] for base in bases):
                raise RuntimeError('an untrusted TLS attempt created a capture')
            print('PASS: Laravel rejected an untrusted SMTP certificate without a capture', flush=True)

            def subjects(base):
                return {item['Subject'] for item in (call(base + '/messages')['messages'] or [])}

            def wait_for(base, expected):
                deadline = time.monotonic() + 30
                while time.monotonic() < deadline:
                    if expected <= subjects(base):
                        return
                    time.sleep(.25)
                raise RuntimeError('queued message was not captured in the expected environment')

            first_subject = 'uncached-b' if args.without_config_cache else 'cached-a'
            php_command(env_b, ['/client.php', 'send', first_subject])
            expected_a = set() if args.without_config_cache else {first_subject}
            expected_b = {first_subject} if args.without_config_cache else set()
            if subjects(bases[0]) != expected_a or subjects(bases[1]) != expected_b:
                raise RuntimeError('Laravel selected an unexpected environment for its runtime settings')
            print('PASS: ' + ('uncached MAIL_URL selected its configured environment' if args.without_config_cache
                              else 'a cached configuration kept its original SMTP credentials'), flush=True)

            php_command(env_a, ['/client.php', 'senaei', 'unused'])
            messages = call(bases[0] + '/messages')['messages'] or []
            senaei = [item for item in messages if item['Subject'] == 'Senaei One-time Password']
            if len(senaei) != 1:
                raise RuntimeError('the selected Senaei mailable did not create exactly one capture')
            otp_path = '/messages/' + senaei[0]['ID'] + '/otp'
            if call(bases[0] + otp_path) != {'code': '004201'}:
                raise RuntimeError('the selected Senaei mailable did not yield its synthetic OTP')
            call(bases[1] + otp_path, expected=404)
            expected_a.add('Senaei One-time Password')
            print('PASS: the selected Senaei mailable was captured and its synthetic OTP was extracted', flush=True)

            php_command(env_a, ['artisan', 'queue:work', 'database', '--sleep=1', '--tries=1',
                                '--timeout=15', '--no-ansi', '--no-interaction'],
                        name=worker_a, detach=True)
            php_command(env_b, ['/client.php', 'queue', 'worker-before-change'])
            expected_a.add('worker-before-change')
            wait_for(bases[0], expected_a)

            configure(env_b)
            php_command(env_b, ['/client.php', 'queue', 'worker-still-a'])
            expected_a.add('worker-still-a')
            wait_for(bases[0], expected_a)
            if subjects(bases[1]) != expected_b:
                raise RuntimeError('the original worker unexpectedly changed environments')
            run(['docker', 'stop', '--time', '4', worker_a])
            resources.discard(worker_a)

            php_command(env_b, ['artisan', 'queue:work', 'database', '--sleep=1', '--tries=1',
                                '--timeout=15', '--no-ansi', '--no-interaction'],
                        name=worker_b, detach=True)
            php_command(env_b, ['/client.php', 'queue', 'worker-after-restart'])
            expected_b.add('worker-after-restart')
            wait_for(bases[1], expected_b)
            if subjects(bases[0]) != expected_a:
                raise RuntimeError('unexpected capture in the first environment')
            print('PASS: the running worker kept its old configuration; a restarted worker used MAIL_URL', flush=True)

            run(['docker', 'stop', '--time', '4', worker_b])
            resources.discard(worker_b)
            call(bases[0] + '/tokens/' + credentials[0][2], 'DELETE', expected=204)
            configure(env_a)
            revoked = php_command(env_a, ['/client.php', 'send', 'revoked'], check=False)
            if revoked.returncode == 0 or 'authentication' not in revoked.stderr:
                raise RuntimeError('Laravel did not reject the revoked credential as expected')
            for base in bases:
                for message in call(base + '/messages')['messages'] or []:
                    call(base + '/messages/' + message['ID'], 'DELETE', expected=204)
                if call(base + '/messages')['messages']:
                    raise RuntimeError('synthetic messages remained after cleanup')
            with sqlite3.connect(database) as db:
                if db.execute('SELECT COUNT(*) FROM jobs').fetchone()[0] or db.execute(
                        'SELECT COUNT(*) FROM failed_jobs').fetchone()[0]:
                    raise RuntimeError('queue or failed-job records remained')
            print('PASS: revoked credential denied; synthetic captures and queued jobs removed', flush=True)

            open_env = temp / 'open.env'
            write_env(open_env, {
                'MP_OPEN_WORKSPACE': '1', 'MP_DATABASE': '/tmp/open.db',
                'MP_UI_BIND_ADDR': '127.0.0.1:8025', 'MP_SMTP_BIND_ADDR': '0.0.0.0:1025',
                'MP_DISABLE_VERSION_CHECK': '1', 'GOPROXY': 'off', 'GOSUMDB': 'off',
            })
            resources.add(open_devlab)
            run(['docker', 'run', '-d', '--rm', '--pull=never', '--name', open_devlab, '--label', label,
                 '--network', network, '--network-alias', 'devlab-plain',
                 '--mount', f'type=bind,src={ROOT},dst=/src,readonly',
                 '--mount', f'type=bind,src={mod_cache},dst=/go/pkg/mod,readonly',
                 '--mount', f'type=bind,src={build_cache},dst=/root/.cache/go-build',
                 '--mount', f'type=bind,src={temp},dst=/fixture,readonly',
                 '--env-file', str(open_env), '-w', '/src', args.tools_image,
                 'go', 'run', '.', '--sendgrid', '', '--twilio', '', '--oursms', '', '--webhook', ''])
            deadline = time.monotonic() + 45
            while True:
                try:
                    call('/readyz', target=open_devlab)
                    break
                except (RuntimeError, subprocess.SubprocessError):
                    if time.monotonic() >= deadline:
                        raise RuntimeError('open DevLab did not become ready')
                    time.sleep(.25)
            run(['docker', 'exec', open_devlab, 'python3', '-c',
                 'import smtplib; s=smtplib.SMTP("127.0.0.1",1025,timeout=5); '
                 's.ehlo(); assert "starttls" not in s.esmtp_features and "auth" not in s.esmtp_features; '
                 's.quit()'])
            plain_env = temp / 'laravel-open.env'
            laravel_env(plain_env, host='devlab-plain')
            configure(plain_env)
            php_command(plain_env, ['/client.php', 'send', 'open-plaintext'])
            open_base = '/api/v1/environments/__messagepit_legacy_environment__'
            open_messages = call(open_base + '/messages', target=open_devlab)['messages'] or []
            if len(open_messages) != 1 or open_messages[0]['Subject'] != 'open-plaintext':
                raise RuntimeError('open plaintext SMTP did not capture the Laravel message')
            call(open_base + '/messages/' + open_messages[0]['ID'], 'DELETE', expected=204,
                 target=open_devlab)
            if call(open_base + '/messages', target=open_devlab)['messages']:
                raise RuntimeError('open workspace capture remained after cleanup')
            print('PASS: open SMTP captured without TLS or authentication; MAIL_ENCRYPTION=tls did not require TLS',
                  flush=True)

            strict_env = temp / 'laravel-strict.env'
            laravel_env(strict_env, url='smtp://devlab-plain:1025?require_tls=1', host='devlab-plain')
            configure(strict_env)
            strict = php_command(strict_env, ['/client.php', 'send', 'strict-plaintext'], check=False)
            if strict.returncode == 0 or 'tls-required' not in strict.stderr:
                raise RuntimeError('Laravel did not reject the plaintext listener with require_tls=1')
            if call(open_base + '/messages', target=open_devlab)['messages']:
                raise RuntimeError('a TLS-required failure created an open workspace capture')
            print('PASS: MAIL_URL require_tls=1 rejected the plaintext listener without a capture', flush=True)

            logs = run(['docker', 'logs', devlab])
            if any(value in logs.stdout + logs.stderr for value in REDACT):
                raise RuntimeError('DevLab logs contained a synthetic credential')
            if tracked_status(repo) != before_status or sha256(vendor_metadata) != before_vendor:
                raise RuntimeError('application tracked status or vendor metadata changed during the drill')
            print('PASS: application source and vendor mounted read-only; tracked status unchanged', flush=True)
        finally:
            cleanup_errors = []
            for name in list(resources):
                result = run(['docker', 'rm', '-f', name], check=False, timeout=20)
                if result.returncode and 'No such container' not in result.stderr:
                    cleanup_errors.append(name)
            if network_created:
                result = run(['docker', 'network', 'rm', network], check=False, timeout=20)
                if result.returncode and 'No such network' not in result.stderr:
                    cleanup_errors.append(network)
            if cleanup_errors:
                raise RuntimeError('test cleanup failed: ' + ', '.join(cleanup_errors))


if __name__ == '__main__':
    main()
