#!/usr/bin/env python3
"""Exercise a local-account SMTP listener using synthetic data and verified TLS."""

import argparse
import base64
import http.cookiejar
import json
import os
import secrets
import smtplib
import socket
import ssl
import subprocess
import tempfile
import time
import urllib.error
import urllib.parse
import urllib.request
from pathlib import Path


class NoRedirect(urllib.request.HTTPRedirectHandler):
    def redirect_request(self, req, fp, code, msg, headers, newurl):
        return None


def client():
    return urllib.request.build_opener(
        urllib.request.HTTPCookieProcessor(http.cookiejar.CookieJar()), NoRedirect()
    )


def request(opener, url, method='GET', body=None, headers=None):
    req = urllib.request.Request(url, data=body, headers=headers or {}, method=method)
    try:
        response = opener.open(req, timeout=15)
    except urllib.error.HTTPError as error:
        response = error
    with response:
        return response.status, response.read()


def api(opener, origin, method, path, data=None, expected=200):
    headers = {'Origin': origin}
    body = None
    if data is not None:
        body = json.dumps(data).encode()
        headers['Content-Type'] = 'application/json'
    status, result = request(opener, origin + path, method, body, headers)
    if status != expected:
        raise RuntimeError(f'{path}: HTTP {status}, expected {expected}')
    return json.loads(result) if result and 200 <= status < 300 else None


def sign_in(opener, origin, password):
    body = urllib.parse.urlencode({
        'username': 'admin', 'password': password, 'return_to': '/groups',
    }).encode()
    status, _ = request(opener, origin + '/auth/login', 'POST', body, {
        'Origin': origin, 'Content-Type': 'application/x-www-form-urlencoded',
    })
    if status != 303:
        raise RuntimeError(f'sign-in returned HTTP {status}, expected 303')


def reserve_ports(count):
    sockets = []
    try:
        for _ in range(count):
            item = socket.socket()
            item.bind(('127.0.0.1', 0))
            sockets.append(item)
        return [item.getsockname()[1] for item in sockets]
    finally:
        for item in sockets:
            item.close()


def certificate(directory):
    config = directory / 'openssl.cnf'
    cert, key = directory / 'cert.pem', directory / 'key.pem'
    config.write_text('''[req]
  distinguished_name=dn
  x509_extensions=ext
  prompt=no
[dn]
  CN=127.0.0.1
[ext]
  subjectAltName=IP:127.0.0.1,DNS:localhost
  basicConstraints=critical,CA:TRUE
  keyUsage=critical,digitalSignature,keyCertSign,keyEncipherment
  extendedKeyUsage=serverAuth
''')
    subprocess.run([
        'openssl', 'req', '-x509', '-newkey', 'rsa:2048', '-nodes', '-days', '1',
        '-config', str(config), '-keyout', str(key), '-out', str(cert),
    ], check=True, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
    return cert, key


def connect_tls(mode, port, context):
    if mode == 'implicit_tls':
        return smtplib.SMTP_SSL('127.0.0.1', port, timeout=5, context=context)
    smtp = smtplib.SMTP('127.0.0.1', port, timeout=5)
    try:
        smtp.starttls(context=context)
    except Exception:
        smtp.close()
        raise
    return smtp


def verify_mode(binary, directory, cert, key, password, mode):
    ui, smtp_port, sendgrid, twilio, webhook = reserve_ports(5)
    origin = f'http://127.0.0.1:{ui}'
    env = {
        'PATH': os.environ.get('PATH', '/usr/bin:/bin'),
        'MP_LOCAL_AUTH': '1',
        'MP_LOCAL_ADMIN_PASSWORD': password,
        'MP_LOCAL_PUBLIC_URL': origin,
        'MP_DATABASE': str(directory / f'{mode}.db'),
        'MP_UI_BIND_ADDR': f'127.0.0.1:{ui}',
        'MP_SMTP_BIND_ADDR': f'127.0.0.1:{smtp_port}',
        'MP_SENDGRID_BIND_ADDR': f'127.0.0.1:{sendgrid}',
        'MP_TWILIO_BIND_ADDR': f'127.0.0.1:{twilio}',
        'MP_WEBHOOK_BIND_ADDR': f'127.0.0.1:{webhook}',
        'MP_DISABLE_VERSION_CHECK': '1',
    }
    if mode != 'no_tls':
        env.update(MP_SMTP_TLS_CERT=str(cert), MP_SMTP_TLS_KEY=str(key))
        env['MP_SMTP_REQUIRE_STARTTLS' if mode == 'starttls' else 'MP_SMTP_REQUIRE_TLS'] = '1'

    secret = ''
    with (directory / f'{mode}.log').open('w+', encoding='utf-8') as log:
        process = subprocess.Popen([str(binary)], env=env, stdout=log, stderr=subprocess.STDOUT)
        try:
            deadline = time.monotonic() + 30
            while time.monotonic() < deadline:
                if process.poll() is not None:
                    raise RuntimeError(mode + ' application exited before readiness')
                try:
                    if request(client(), origin + '/readyz')[0] == 200:
                        break
                except (OSError, urllib.error.URLError):
                    time.sleep(.1)
            else:
                raise RuntimeError(mode + ' readiness timed out')

            admin = client()
            sign_in(admin, origin, password)
            group = api(admin, origin, 'POST', '/api/v1/groups', {'name': 'TLS smoke'}, 201)['id']
            project = api(admin, origin, 'POST', f'/api/v1/groups/{group}/projects', {'name': 'TLS test'}, 201)['id']
            environments = api(admin, origin, 'GET', f'/api/v1/projects/{project}/environments')
            base = f"/api/v1/environments/{environments['environments'][0]['id']}"
            token = api(admin, origin, 'POST', base + '/tokens', {
                'name': 'TLS developer', 'role': 'developer', 'ttl_seconds': 3600,
            }, 201)
            secret = token['secret']
            username = 'mpt_' + token['token']['id']

            if mode in ('no_tls', 'starttls'):
                with smtplib.SMTP('127.0.0.1', smtp_port, timeout=5) as smtp:
                    smtp.ehlo()
                    if 'auth' in smtp.esmtp_features:
                        raise RuntimeError(mode + ' advertised plaintext AUTH')
                    fake = base64.b64encode(b'\0fake\0fake').decode()
                    code, _ = smtp.docmd('AUTH', 'PLAIN ' + fake)
                    if code != (504 if mode == 'no_tls' else 530):
                        raise RuntimeError(f'{mode} accepted plaintext AUTH: {code}')
                    code, _ = smtp.mail('sender@example.test')
                    if code != 530:
                        raise RuntimeError(f'{mode} accepted plaintext MAIL: {code}')

            if mode != 'no_tls':
                try:
                    untrusted = connect_tls(mode, smtp_port, ssl.create_default_context())
                except ssl.SSLCertVerificationError:
                    pass
                else:
                    untrusted.close()
                    raise RuntimeError(mode + ' accepted an untrusted certificate')

                trusted = ssl.create_default_context(cafile=str(cert))
                with connect_tls(mode, smtp_port, trusted) as smtp:
                    try:
                        smtp.login(username, 'incorrect-synthetic-secret')
                    except smtplib.SMTPAuthenticationError:
                        pass
                    else:
                        raise RuntimeError(mode + ' accepted incorrect credentials')
                with connect_tls(mode, smtp_port, trusted) as smtp:
                    smtp.login(username, secret)
                    smtp.sendmail('sender@example.test', ['recipient@example.test'], (
                        'From: sender@example.test\r\nTo: recipient@example.test\r\n'
                        'Subject: TLS smoke\r\n\r\nSynthetic TLS message\r\n'
                    ))
                messages = api(admin, origin, 'GET', base + '/messages')['messages']
                if len(messages) != 1:
                    raise RuntimeError(mode + ' did not capture exactly one scoped message')
                api(admin, origin, 'DELETE', base + '/tokens/' + token['token']['id'], expected=204)
                with connect_tls(mode, smtp_port, trusted) as smtp:
                    try:
                        smtp.login(username, secret)
                    except smtplib.SMTPAuthenticationError:
                        pass
                    else:
                        raise RuntimeError(mode + ' accepted revoked credentials')
            print('PASS:', mode, 'transport and authentication checks', flush=True)
        finally:
            process.terminate()
            try:
                process.wait(timeout=10)
            except subprocess.TimeoutExpired:
                process.kill()
                process.wait(timeout=5)
            log.seek(0)
            contents = log.read()
            if password in contents or (secret and secret in contents):
                raise RuntimeError(mode + ' leaked a synthetic secret into logs')


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('binary', type=Path, help='path to a locally built MIM DevLab executable')
    binary = parser.parse_args().binary.resolve(strict=True)
    password = secrets.token_urlsafe(24)
    with tempfile.TemporaryDirectory(prefix='mim-devlab-smtp-tls-') as temp:
        directory = Path(temp)
        cert, key = certificate(directory)
        for mode in ('no_tls', 'starttls', 'implicit_tls'):
            verify_mode(binary, directory, cert, key, password, mode)


if __name__ == '__main__':
    main()
