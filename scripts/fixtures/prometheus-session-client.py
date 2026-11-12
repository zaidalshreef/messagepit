"""Check integrated metrics access using synthetic loopback sessions."""
import http.cookiejar
import json
import sys
import urllib.error
import urllib.parse
import urllib.request

password = json.load(sys.stdin)["password"]
origin = "http://127.0.0.1:8025"


class NoRedirect(urllib.request.HTTPRedirectHandler):
    def redirect_request(self, req, fp, code, msg, headers, newurl):
        return None


def client():
    return urllib.request.build_opener(
        urllib.request.ProxyHandler({}),
        urllib.request.HTTPCookieProcessor(http.cookiejar.CookieJar()),
        NoRedirect(),
    )


def call(opener, method, path, data=None, content_type=None):
    headers = {"Origin": origin}
    if content_type:
        headers["Content-Type"] = content_type
    req = urllib.request.Request(origin + path, data=data, headers=headers, method=method)
    try:
        response = opener.open(req, timeout=5)
    except urllib.error.HTTPError as error:
        response = error
    with response:
        return response.status, response.read()


def login(opener, username, secret):
    form = urllib.parse.urlencode({"username": username, "password": secret}).encode()
    status, _ = call(opener, "POST", "/auth/login", form, "application/x-www-form-urlencoded")
    if status != 303:
        raise RuntimeError("synthetic user could not sign in")


anonymous, admin, member = client(), client(), client()
if call(anonymous, "GET", "/metrics")[0] != 401:
    raise RuntimeError("anonymous user could access integrated metrics")
login(admin, "admin", password)
user = json.dumps({"username": "metricsuser", "password": "synthetic-member-password"}).encode()
if call(admin, "POST", "/api/v1/local-users", user, "application/json")[0] != 201:
    raise RuntimeError("synthetic user could not be created")
status, body = call(admin, "POST", "/api/v1/groups", b'{"name":"Metrics test"}', "application/json")
if status != 201:
    raise RuntimeError("synthetic group could not be created")
group = json.loads(body)["id"]
membership = json.dumps({"subject": "metricsuser"}).encode()
if call(admin, "POST", f"/api/v1/groups/{group}/members", membership, "application/json")[0] != 204:
    raise RuntimeError("synthetic group membership could not be created")
status, body = call(admin, "POST", f"/api/v1/groups/{group}/projects", b'{"name":"Metrics project"}', "application/json")
if status != 201:
    raise RuntimeError("synthetic project could not be created")
project = json.loads(body)["id"]
grant = json.dumps({"subject": "metricsuser", "role": "admin"}).encode()
if call(admin, "POST", f"/api/v1/projects/{project}/members", grant, "application/json")[0] != 204:
    raise RuntimeError("synthetic project administrator could not be granted")
login(member, "metricsuser", "synthetic-member-password")
if call(member, "GET", f"/api/v1/projects/{project}")[0] != 200:
    raise RuntimeError("synthetic project administrator cannot access the granted project")
if call(member, "GET", "/metrics")[0] != 403:
    raise RuntimeError("project administrator could access instance-wide metrics")
status, body = call(admin, "GET", "/metrics")
if status != 200 or b"messagepit_" not in body:
    raise RuntimeError("administrator could not inspect integrated metrics")
print("PASS: integrated metrics require a system-administrator session, not a project role")
