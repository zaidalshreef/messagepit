#!/usr/bin/env python3
"""Exercise scheduled SMTP using a disposable network-isolated workspace."""
import base64
import datetime
import email
import email.policy
import email.utils
import http.server
import http.cookiejar
import json
import os
import queue
import smtplib
import ssl
import sys
import threading
import time
import urllib.error
import urllib.parse
import urllib.request

MODE = os.environ.get("MIM_DEVLAB_SMTP_SCHEDULE_FIXTURE")
ORIGIN = "http://127.0.0.1:8025"
if MODE not in ("standalone", "open", "local") or os.environ.get("MP_DATABASE") != "/tmp/devlab.db":
    raise SystemExit("Refusing to run outside the disposable scheduled SMTP fixture")
with open("/proc/mounts", encoding="utf-8") as mounts:
    if not any(line.split()[1:3] == ["/tmp", "tmpfs"] for line in mounts):
        raise SystemExit("The fixture database must be on a disposable tmpfs")


class NoRedirect(urllib.request.HTTPRedirectHandler):
    def redirect_request(self, req, fp, code, msg, headers, newurl):
        return None


opener = urllib.request.build_opener(urllib.request.ProxyHandler({}), urllib.request.HTTPCookieProcessor(http.cookiejar.CookieJar()), NoRedirect())


def request(method, path, body=None, expected=200):
    public_origin = os.environ.get("MP_LOCAL_PUBLIC_URL", ORIGIN) if MODE == "local" else ORIGIN
    headers = {"Origin": public_origin}
    if MODE == "local":
        headers["Host"] = urllib.parse.urlparse(public_origin).netloc
    if isinstance(body, dict):
        body = json.dumps(body).encode()
        headers["Content-Type"] = "application/json"
    elif isinstance(body, bytes):
        headers["Content-Type"] = "application/x-www-form-urlencoded"
    req = urllib.request.Request(ORIGIN + path, data=body, headers=headers, method=method)
    try:
        response = opener.open(req, timeout=15)
    except urllib.error.HTTPError as error:
        response = error
    with response:
        data = response.read()
        if response.status != expected:
            raise AssertionError(f"Synthetic management request returned {response.status}, expected {expected}")
        return json.loads(data) if data and response.headers.get_content_type() == "application/json" else data


for attempt in range(100):
    try:
        request("GET", "/readyz")
        break
    except (OSError, AssertionError):
        if attempt == 99:
            raise
        time.sleep(.25)

token = None
other = None
if MODE == "local":
    login = urllib.parse.urlencode({"username": "admin", "password": os.environ["MP_LOCAL_ADMIN_PASSWORD"]}).encode()
    request("POST", "/auth/login", login, expected=303)
    group = request("POST", "/api/v1/groups", {"name": "Scheduled SMTP fixture"}, expected=201)["id"]
    projects = [request("POST", f"/api/v1/groups/{group}/projects", {"name": name}, expected=201)["id"]
                for name in ("SMTP project", "Other project")]
    environments = [request("GET", f"/api/v1/projects/{project}/environments")["environments"][0]["id"] for project in projects]
    base = f"/api/v1/environments/{environments[0]}"
    other = f"/api/v1/environments/{environments[1]}"
    token = request("POST", base + "/tokens", {"name": "Scheduled SMTP", "role": "developer", "ttl_seconds": 3600}, expected=201)
    viewer = request("POST", base + "/tokens", {"name": "Viewer", "role": "viewer", "ttl_seconds": 3600}, expected=201)
    try:
        with smtplib.SMTP("localhost", 1025, timeout=10) as smtp:
            smtp.login("mpt_" + viewer["token"]["id"], viewer["secret"])
    except smtplib.SMTPAuthenticationError:
        pass
    else:
        raise AssertionError("Viewer credential authenticated for SMTP writing")
elif MODE == "open":
    base = "/api/v1/environments/__messagepit_legacy_environment__"
else:
    base = "/api/v1"


def rfc_date(seconds):
    return email.utils.format_datetime(datetime.datetime.now(datetime.timezone.utc) + datetime.timedelta(seconds=seconds))


def message(subject, message_id, schedule=None):
    header = f"X-Mailgun-Deliver-By: {schedule}\r\n" if schedule is not None else ""
    return (f"From: sender@example.test\r\nTo: recipient@example.test\r\nSubject: {subject}\r\n"
            f"Message-ID: <{message_id}>\r\n{header}X-PM-Tag: smtp-schedule-runtime\r\n"
            "X-PM-Metadata-Scenario: smtp-schedule-runtime\r\n\r\nSynthetic body\r\n").encode()


def submit(smtp, body, recipients=("recipient@example.test", "blind@example.test")):
    if smtp.mail("sender@example.test")[0] != 250:
        raise AssertionError("SMTP sender was rejected")
    for address in recipients:
        if smtp.rcpt(address)[0] != 250:
            raise AssertionError("SMTP recipient was rejected")
    status, reply = smtp.data(body)
    if status != 250:
        raise smtplib.SMTPDataError(status, reply)
    return reply.decode("ascii").rsplit(" ", 1)[-1]


def connect(tls=False):
    smtp = smtplib.SMTP("localhost", 1025, timeout=10)
    smtp.ehlo()
    if tls:
        smtp.starttls(context=ssl.create_default_context(cafile="/tmp/smtp-cert.pem"))
        smtp.ehlo()
    if token:
        smtp.login("mpt_" + token["token"]["id"], token["secret"])
    return smtp


def recipient_variable_message(message_id, entries, schedule=None):
    fields = [json.dumps(address) + ":" + json.dumps({"name": name, "id": marker, "unused": "private-" + marker},
                                                       ensure_ascii=True, separators=(",", ":"))
              for address, name, marker in entries]
    variables = "{" + ",\r\n ".join(fields) + "}"
    event = json.dumps({"category": "smtp-%recipient.id%", "unique_args": {"event": "%recipient.id%"}}, separators=(",", ":"))
    date_header = f"X-Mailgun-Deliver-By: {schedule}\r\n" if schedule else ""
    attachment = base64.b64encode(b"Attachment %recipient.name%").decode("ascii")
    return ("From: sender@example.test\r\nTo: %recipient%\r\nSubject: Welcome %recipient.name%\r\n"
            f"Message-ID: <{message_id}>\r\nX-Mailgun-Recipient-Variables: {variables}\r\n"
            "X-Mailgun-Variables: {\"personal\":\"%recipient.name%\",\"id\":\"%recipient.id%\",\"unsafe\":\"<img src=x onerror=alert(1)>\"}\r\n"
            f"X-PM-Metadata-Team: quality\r\nX-SMTPAPI: {event}\r\n{date_header}"
            "MIME-Version: 1.0\r\nContent-Type: multipart/mixed; boundary=outer\r\n\r\n"
            "--outer\r\nContent-Type: text/plain; charset=utf-8\r\n\r\nHello %recipient.name%\r\n"
            "--outer\r\nContent-Type: text/html; charset=utf-8\r\n\r\n<p>Hello %recipient.name%</p>\r\n"
            "--outer\r\nContent-Type: text/plain; name=fixture.txt\r\nContent-Disposition: attachment; filename=fixture.txt\r\n"
            f"Content-Transfer-Encoding: base64\r\n\r\n{attachment}\r\n--outer--\r\n").encode("utf-8")


def recipient_container_message(message_id, entries, schedule=None):
    variables = {address: {"name": name, "id": marker, "unused": "wrapper-private-" + marker}
                 for address, name, marker in entries}
    encoded = base64.b64encode(json.dumps(variables, ensure_ascii=True).encode("utf-8"))
    inner = recipient_variable_message(message_id, entries, schedule)
    return (b"From: wrapper@example.test\r\nMIME-Version: 1.0\r\n"
            b"Content-Type: multipart/mailgun-variables; boundary=variables-wrapper\r\n\r\n"
            b"--variables-wrapper\r\nContent-Type: application/json\r\nContent-Transfer-Encoding: base64\r\n\r\n"
            + encoded + b"\r\n--variables-wrapper\r\nContent-Type: message/rfc822\r\n\r\n"
            + inner + b"\r\n--variables-wrapper--\r\n")


make_recipient_message = (recipient_container_message if os.environ.get("MIM_DEVLAB_SMTP_VARIABLE_CONTAINER_FIXTURE") == "1"
                          else recipient_variable_message)


queue_path = base + "/scheduled-emails"
if os.environ.get("MIM_DEVLAB_SMTP_RECIPIENT_VARIABLES_FIXTURE") == "1" and os.environ.get("MIM_DEVLAB_SMTP_SCHEDULE_BROWSER") != "1":
    if MODE == "open":
        group = request("POST", "/api/v1/groups", {"name": "Other recipient-variable fixture"}, expected=201)["id"]
        project = request("POST", f"/api/v1/groups/{group}/projects", {"name": "Other project"}, expected=201)["id"]
        other = "/api/v1/environments/" + request("GET", f"/api/v1/projects/{project}/environments")["environments"][0]["id"]
    immediate = [("alice@example.test", "Alice", "runtimealice"), ("badr@example.test", "بدر", "runtimebadr")]
    delayed = [("tls-one@example.test", "TLS One", "runtimetlsone"), ("tls-two@example.test", "TLS Two", "runtimetlstwo")]
    canceled = [("carol@example.test", "Carol", "runtimecarol"), ("dana@example.test", "Dana", "runtimedana")]
    with connect() as plain:
        invalid = b"From: sender@example.test\r\nTo: %recipient%\r\nSubject: Invalid\r\nX-Mailgun-Recipient-Variables: {bad}\r\n\r\nBody\r\n"
        try:
            submit(plain, invalid, [item[0] for item in immediate])
        except smtplib.SMTPDataError as error:
            if error.smtp_code != 550:
                raise AssertionError("Invalid recipient variables did not return 550") from error
        else:
            raise AssertionError("Invalid recipient variables were accepted")
        submit(plain, make_recipient_message("recipient-immediate@example.test", immediate), [item[0] for item in immediate])
        cancel_id = submit(plain, make_recipient_message("recipient-canceled@example.test", canceled, rfc_date(3600)), [item[0] for item in canceled])
    with connect(tls=True) as secure:
        job = submit(secure, make_recipient_message("recipient-delayed@example.test", delayed, rfc_date(8)), [item[0] for item in delayed])
    pending = request("GET", queue_path)["scheduled"]
    if len(pending) != 2 or {item["id"] for item in pending} != {job, cancel_id} or any(item["count"] != 2 for item in pending):
        raise AssertionError("Recipient-variable batches were not queued separately")
    request("DELETE", queue_path + "/" + cancel_id, expected=204)
    deadline = time.monotonic() + 20
    while True:
        pending = request("GET", queue_path)["scheduled"]
        records = request("GET", base + "/messages")["messages"]
        if not pending and len(records) == 4:
            break
        if time.monotonic() > deadline:
            raise AssertionError("Scheduled recipient-variable batch did not release")
        time.sleep(.25)
    expected = {address: (name, marker) for address, name, marker in immediate + delayed}
    for item in records:
        path = f"/api/v1/message/{item['ID']}" if MODE == "standalone" else f"{base}/messages/{item['ID']}"
        detail = request("GET", path)
        raw = request("GET", path + "/raw")
        if len(detail.get("To", [])) != 1 or detail["To"][0]["Address"] not in expected:
            raise AssertionError("Recipient-variable capture has the wrong recipient")
        address = detail["To"][0]["Address"]
        name, marker = expected[address]
        if detail["Subject"] != "Welcome " + name or "Hello " + name not in detail["Text"] or "Hello " + name not in detail["HTML"]:
            raise AssertionError("Recipient-variable subject or body was incorrect")
        if detail.get("CaptureMetadata") != {"personal": name, "id": marker, "unsafe": "<img src=x onerror=alert(1)>", "team": "quality", "event": marker}:
            raise AssertionError("Recipient-variable metadata was incorrect")
        if detail.get("CaptureMetadataUnavailable") or "smtp-" + marker not in detail.get("Tags", []):
            raise AssertionError("Recipient-variable tag or metadata status was incorrect")
        if b"x-mailgun-recipient-variables" in raw.lower() or b"private-" in raw or b"multipart/mailgun-variables" in raw.lower():
            raise AssertionError("Private recipient variables remained in the capture")
        for other_address in expected:
            if other_address != address and other_address.encode() in raw:
                field = next(line.decode("utf-8", "replace") for line in raw.splitlines() if other_address.encode() in line)
                raise AssertionError(f"Raw capture for {address} contains other recipient {other_address}: {field}")
        parsed = email.message_from_bytes(raw, policy=email.policy.default)
        attachments = [part.get_payload(decode=True) for part in parsed.walk() if part.get_content_disposition() == "attachment"]
        if attachments != [b"Attachment %recipient.name%"]:
            raise AssertionError("Recipient-variable capture changed the attachment")
        search_path = "/api/v1/search" if MODE == "standalone" else base + "/messages"
        query = urllib.parse.urlencode({"query": marker})
        found = request("GET", search_path + "?" + query)["messages"]
        if len(found) != 1 or found[0]["ID"] != item["ID"]:
            raise AssertionError("Recipient-variable metadata search found the wrong capture")
        if other and request("GET", other + "/messages?" + query)["messages"]:
            raise AssertionError("Recipient-variable metadata search crossed environments")
    if make_recipient_message == recipient_container_message:
        api_entries = [("api-one@example.test", "API One", "api-one"), ("api-two@example.test", "API Two", "api-two")]
        container = make_recipient_message("recipient-http@example.test", api_entries)
        boundary = b"devlab-http-container-fixture"
        body = (b"--" + boundary + b"\r\nContent-Disposition: form-data; name=\"to\"\r\n\r\n"
                b"api-one@example.test, api-two@example.test\r\n--" + boundary +
                b"\r\nContent-Disposition: form-data; name=\"message\"; filename=\"message.eml\"\r\n"
                b"Content-Type: message/rfc822\r\n\r\n" + container + b"\r\n--" + boundary + b"--\r\n")
        headers = {"Content-Type": "multipart/form-data; boundary=" + boundary.decode("ascii")}
        if token:
            headers["Authorization"] = "Basic " + base64.b64encode(("api:" + token["secret"]).encode()).decode("ascii")
        upload = urllib.request.Request("http://127.0.0.1:8026/v3/example.test/messages.mime", data=body, headers=headers, method="POST")
        with opener.open(upload, timeout=15) as response:
            if response.status != 200:
                raise AssertionError("HTTP MIME container was rejected")
        api_records = [item for item in request("GET", base + "/messages")["messages"] if item["Subject"] in ("Welcome API One", "Welcome API Two")]
        if len(api_records) != 2:
            raise AssertionError("HTTP container did not create two personalized captures")
        for item in api_records:
            path = f"/api/v1/message/{item['ID']}" if MODE == "standalone" else f"{base}/messages/{item['ID']}"
            raw = request("GET", path + "/raw")
            if b"multipart/mailgun-variables" in raw.lower() or b"x-mailgun-recipient-variables" in raw.lower():
                raise AssertionError("HTTP capture retained private container data")
    if token:
        reader = urllib.request.build_opener(urllib.request.ProxyHandler({}), NoRedirect())
        public_origin = os.environ["MP_LOCAL_PUBLIC_URL"]
        reader_headers = {"Origin": public_origin, "Host": urllib.parse.urlparse(public_origin).netloc, "Authorization": "Bearer " + viewer["secret"]}

        def reader_get(path):
            req = urllib.request.Request(ORIGIN + path, headers=reader_headers, method="GET")
            try:
                response = reader.open(req, timeout=10)
            except urllib.error.HTTPError as error:
                response = error
            with response:
                return response.status, response.read()

        query = urllib.parse.urlencode({"query": "runtimealice"})
        status, body = reader_get(base + "/messages?" + query)
        found = json.loads(body)["messages"] if status == 200 else []
        if len(found) != 1 or found[0]["To"][0]["Address"] != "alice@example.test":
            raise AssertionError("Authorized viewer could not search recipient metadata")
        status, body = reader_get(base + "/messages/" + found[0]["ID"])
        if status != 200 or json.loads(body).get("CaptureMetadata", {}).get("event") != "runtimealice":
            raise AssertionError("Authorized viewer could not inspect recipient metadata")
        status, _ = reader_get(other + "/messages?" + query)
        if status != 404:
            raise AssertionError("Viewer searched another environment's recipient metadata")
        request("DELETE", base + "/tokens/" + viewer["token"]["id"], expected=204)
        status, _ = reader_get(base + "/messages?" + query)
        if status != 401:
            raise AssertionError("Revoked viewer still searched recipient metadata")
        request("DELETE", base + "/tokens/" + token["token"]["id"], expected=204)
        try:
            with connect() as denied:
                submit(denied, make_recipient_message("recipient-revoked@example.test", immediate), [item[0] for item in immediate])
        except smtplib.SMTPException:
            pass
        else:
            raise AssertionError("Revoked SMTP credential submitted a recipient-variable capture")
    print(json.dumps({"result": "PASS", "mode": MODE, "format": "container" if make_recipient_message == recipient_container_message else "folded header", "checks": ["plaintext", "verified STARTTLS", "metadata and tags", "privacy", "attachments", "queue release and cancellation", "scope and credential denial"]}))
    sys.exit(0)
if os.environ.get("MIM_DEVLAB_SMTP_SUBSTITUTIONS_FIXTURE") == "1" and os.environ.get("MIM_DEVLAB_SMTP_SCHEDULE_BROWSER") != "1":
    if MODE == "open":
        group = request("POST", "/api/v1/groups", {"name": "Other substitution fixture"}, expected=201)["id"]
        project = request("POST", f"/api/v1/groups/{group}/projects", {"name": "Other project"}, expected=201)["id"]
        other = "/api/v1/environments/" + request("GET", f"/api/v1/projects/{project}/environments")["environments"][0]["id"]

    events = queue.Queue()
    receiver = None
    if MODE == "standalone":
        if os.environ.get("MP_EMAIL_WEBHOOK_URL") != "http://127.0.0.1:19090/events":
            raise AssertionError("The event receiver must be the isolated loopback fixture")

        class Handler(http.server.BaseHTTPRequestHandler):
            def do_POST(self):
                if self.path != "/events":
                    self.send_error(404)
                    return
                for event in json.loads(self.rfile.read(int(self.headers.get("Content-Length", "0")))):
                    events.put(event)
                self.send_response(200)
                self.end_headers()

            def log_message(self, *_args):
                pass

        receiver = http.server.ThreadingHTTPServer(("127.0.0.1", 19090), Handler)
        threading.Thread(target=receiver.serve_forever, daemon=True).start()

    def substitution_message(message_id, options):
        encoded = json.dumps(options, separators=(",", ":"))
        return ("From: sender@example.test\r\nTo: placeholder@example.test\r\nSubject: Hello -name-\r\n"
                f"Message-ID: <{message_id}>\r\nX-SMTPAPI: {encoded}\r\n"
                "X-PM-Metadata-Team: transport\r\nX-Mailgun-Variables: {\"run\":\"smtp\"}\r\n"
                "MIME-Version: 1.0\r\nContent-Type: multipart/mixed; boundary=outer\r\n\r\n"
                "--outer\r\nContent-Type: multipart/alternative; boundary=inner\r\n\r\n"
                "--inner\r\nContent-Type: text/plain; charset=utf-8\r\n\r\nHello -name-\r\n"
                "--inner\r\nContent-Type: text/html; charset=utf-8\r\n\r\n<p>Hello -name-</p>\r\n--inner--\r\n"
                "--outer\r\nContent-Type: text/plain; name=fixture.txt\r\nContent-Disposition: attachment; filename=fixture.txt\r\n"
                "Content-Transfer-Encoding: base64\r\n\r\nQXR0YWNobWVudCAtbmFtZS0=\r\n--outer--\r\n").encode()

    now = int(time.time())
    options = {"to": ["alice@example.test", "badr@example.test", "carol@example.test"],
               "sub": {"-name-": ["Alice", "Badr", "Carol"], "-id-": ["alpha", "beta", "gamma"]},
               "send_each_at": [now - 1, now + 8, now + 120], "unique_args": {"flow": "-id-"}}
    with connect() as plain:
        try:
            submit(plain, substitution_message("invalid@example.test", {"sub": {"-name-": [None]}}))
        except smtplib.SMTPDataError as error:
            if error.smtp_code != 550:
                raise AssertionError("Invalid substitutions did not return 550") from error
        else:
            raise AssertionError("Invalid substitutions were accepted")
        job = submit(plain, substitution_message("mixed-substitution@example.test", options))
    with connect(tls=True) as secure:
        submit(secure, substitution_message("tls-substitution@example.test", {
            "to": ["tls-one@example.test", "tls-two@example.test"],
            "sub": {"-name-": ["TLS One", "TLS Two"], "-id-": ["tlsone", "tlstwo"]},
            "unique_args": {"flow": "-id-"},
        }), ["placeholder@example.test"])
    pending = request("GET", queue_path)["scheduled"]
    records = request("GET", base + "/messages")["messages"]
    if len(pending) != 1 or pending[0]["id"] != job or pending[0]["count"] != 2 or len(records) != 3:
        raise AssertionError("Personalized mixed-time batch was not accepted atomically")
    if other and (request("GET", other + "/scheduled-emails")["scheduled"] or request("GET", other + "/messages")["messages"]):
        raise AssertionError("Personalized SMTP crossed environments")
    deadline = time.monotonic() + 20
    while True:
        pending = request("GET", queue_path)["scheduled"]
        records = request("GET", base + "/messages")["messages"]
        if len(pending) == 1 and pending[0]["count"] == 1 and len(records) == 4:
            break
        if time.monotonic() > deadline:
            raise AssertionError("Personalized pending batch did not advance")
        time.sleep(.25)
    request("DELETE", queue_path + "/" + job, expected=204)
    expected = {"alice@example.test": ("Alice", "alpha"), "badr@example.test": ("Badr", "beta"),
                "tls-one@example.test": ("TLS One", "tlsone"), "tls-two@example.test": ("TLS Two", "tlstwo")}
    seen = set()
    for item in records:
        path = f"/api/v1/message/{item['ID']}" if MODE == "standalone" else f"{base}/messages/{item['ID']}"
        detail = request("GET", path)
        raw = request("GET", path + "/raw")
        if len(detail.get("To", [])) != 1:
            raise AssertionError("Personalized capture did not isolate its recipient")
        address = detail["To"][0]["Address"]
        if address not in expected:
            raise AssertionError("Canceled or unknown recipient appeared")
        name, flow = expected[address]
        seen.add(address)
        if detail["Subject"] != "Hello " + name or "Hello " + name not in detail["Text"] or "Hello " + name not in detail["HTML"]:
            raise AssertionError("Personalized subject or MIME body was incorrect")
        if b'"sub"' in raw or b"placeholder@example.test" in raw or b"carol@example.test" in raw:
            raise AssertionError("Private routing data leaked into a capture")
        parsed = email.message_from_bytes(raw, policy=email.policy.default)
        header = json.loads(str(parsed["X-SMTPAPI"]))
        attachments = [part.get_payload(decode=True) for part in parsed.walk() if part.get_content_disposition() == "attachment"]
        if header["unique_args"]["flow"] != flow or attachments != [b"Attachment -name-"]:
            raise AssertionError("Personalized event argument or attachment was incorrect")
        if detail.get("CaptureMetadata") != {"team": "transport", "run": "smtp", "flow": flow} or detail.get("CaptureMetadataUnavailable"):
            raise AssertionError("Personalized event argument did not reach shared metadata")
        search_path = "/api/v1/search" if MODE == "standalone" else base + "/messages"
        found = request("GET", search_path + "?" + urllib.parse.urlencode({"query": flow}))["messages"]
        if len(found) != 1 or found[0]["ID"] != item["ID"]:
            raise AssertionError("Personalized event argument search found the wrong capture")
        if other and request("GET", other + "/messages?" + urllib.parse.urlencode({"query": flow}))["messages"]:
            raise AssertionError("Personalized event argument search crossed environments")
    if seen != set(expected) or request("GET", queue_path)["scheduled"]:
        raise AssertionError("Personalized cancellation or capture count was incorrect")
    if receiver:
        try:
            received = [events.get(timeout=10) for _ in range(8)]
            for flow in ("alpha", "beta", "tlsone", "tlstwo"):
                if len([event for event in received if event.get("flow") == flow]) != 2:
                    raise AssertionError("Standalone simulated events lost personalized arguments")
        finally:
            receiver.shutdown()
            receiver.server_close()
    if token:
        request("DELETE", base + "/tokens/" + token["token"]["id"], expected=204)
        try:
            with connect() as denied:
                submit(denied, substitution_message("revoked@example.test", options))
        except smtplib.SMTPException:
            pass
        else:
            raise AssertionError("Revoked SMTP credential submitted a personalized capture")
    checks = ["plaintext", "verified STARTTLS", "MIME and attachments", "private substitutions", "mixed times", "cancellation", "event argument metadata and search"]
    checks.append("simulated loopback events" if MODE == "standalone" else "workspace isolation")
    print(json.dumps({"result": "PASS", "mode": MODE, "checks": checks}))
    sys.exit(0)
if os.environ.get("MIM_DEVLAB_SMTP_API_FIXTURE") == "1" and os.environ.get("MIM_DEVLAB_SMTP_SCHEDULE_BROWSER") != "1":
    now = int(time.time())
    targets = ["alice@example.test", "badr@example.test", "carol@example.test"]

    def api_message(subject, message_id, options, empty_copies=False):
        copies = "Cc: \r\nBcc: \r\n" if empty_copies else ""
        return (f"From: sender@example.test\r\nTo: placeholder@example.test\r\nSubject: {subject}\r\n"
                f"Message-ID: <{message_id}>\r\n{copies}X-SMTPAPI: {json.dumps(options, separators=(',', ':'))}\r\n"
                "X-PM-Tag: smtp-api-runtime\r\n\r\nSynthetic body\r\n").encode()

    with connect() as plain:
        try:
            submit(plain, api_message("Invalid SMTP API", "invalid-api@example.test", {"send_at": None}))
        except smtplib.SMTPDataError as error:
            if error.smtp_code != 550:
                raise AssertionError("Invalid SMTP API schedule did not return 550") from error
        else:
            raise AssertionError("Invalid SMTP API schedule was accepted")
        job = submit(plain, api_message("Mixed SMTP API", "mixed-api@example.test", {
            "to": targets, "send_each_at": [now - 5, now + 8, now + 120],
            "category": "smtp-api-runtime", "unique_args": {"scenario": "synthetic"},
        }))
    with connect(tls=True) as secure:
        submit(secure, api_message("TLS SMTP API", "tls-api@example.test", {
            "to": ["tls-one@example.test", "tls-two@example.test"], "category": "smtp-api-runtime",
        }, empty_copies=True))
    pending = request("GET", queue_path)["scheduled"]
    records = request("GET", base + "/messages")["messages"]
    if len(pending) != 1 or pending[0]["id"] != job or pending[0]["count"] != 2 or len(records) != 3:
        raise AssertionError("Mixed SMTP API batch was not accepted atomically")
    if other and request("GET", other + "/scheduled-emails")["scheduled"]:
        raise AssertionError("SMTP API batch crossed environments")
    deadline = time.monotonic() + 20
    while True:
        pending = request("GET", queue_path)["scheduled"]
        records = request("GET", base + "/messages")["messages"]
        if len(pending) == 1 and pending[0]["count"] == 1 and len(records) == 4:
            break
        if time.monotonic() > deadline:
            raise AssertionError("SMTP API batch did not advance its first scheduled recipient")
        time.sleep(.25)
    request("DELETE", queue_path + "/" + job, expected=204)
    if request("GET", queue_path)["scheduled"]:
        raise AssertionError("SMTP API cancellation left a pending recipient")
    seen = set()
    for item in records:
        path = f"/api/v1/message/{item['ID']}" if MODE == "standalone" else f"{base}/messages/{item['ID']}"
        detail = request("GET", path)
        raw = request("GET", path + "/raw")
        recipients = detail.get("To", [])
        if len(recipients) != 1:
            raise AssertionError("SMTP API capture did not isolate its recipient")
        address = recipients[0]["Address"]
        seen.add(address)
        private = targets + ["tls-one@example.test", "tls-two@example.test", "placeholder@example.test"]
        if any(other_address.encode() in raw for other_address in private if other_address != address):
            raise AssertionError("SMTP API capture exposed another recipient")
        if b"send_each_at" in raw or b"Synthetic body" not in raw or "smtp-api-runtime" not in detail.get("Tags", []):
            raise AssertionError("SMTP API capture lost content or retained routing data")
    if seen != {"alice@example.test", "badr@example.test", "tls-one@example.test", "tls-two@example.test"}:
        raise AssertionError("SMTP API capture recipients or cancellation are incorrect")
    if token:
        request("DELETE", base + "/tokens/" + token["token"]["id"], expected=204)
        try:
            with connect() as denied:
                submit(denied, api_message("Revoked SMTP API", "revoked-api@example.test", {"to": ["one@example.test"]}))
        except smtplib.SMTPException:
            pass
        else:
            raise AssertionError("Revoked SMTP credential submitted an expanded capture")
    print(json.dumps({"result": "PASS", "mode": MODE, "checks": ["plaintext", "verified STARTTLS", "recipient privacy", "mixed times", "queue advancement", "cancellation", "invalid schedule", "scope"]}))
    sys.exit(0)
if os.environ.get("MIM_DEVLAB_SMTP_SCHEDULE_BROWSER") == "1":
    with connect(tls=True) as smtp:
        if os.environ.get("MIM_DEVLAB_SMTP_RECIPIENT_VARIABLES_FIXTURE") == "1":
            immediate = [("alice@example.test", "Alice", "browseralice"), ("badr@example.test", "Badr", "browserbadr")]
            delayed = [("carol@example.test", "Carol", "browsercarol"), ("dana@example.test", "Dana", "browserdana")]
            submit(smtp, make_recipient_message("browser-recipient-immediate@example.test", immediate), [item[0] for item in immediate])
            job = submit(smtp, make_recipient_message("browser-recipient-delayed@example.test", delayed, rfc_date(3600)), [item[0] for item in delayed])
        elif os.environ.get("MIM_DEVLAB_SMTP_SUBSTITUTIONS_FIXTURE") == "1":
            options = json.dumps({"to": ["alice@example.test", "badr@example.test"], "sub": {"-name-": ["Alice", "Badr"]},
                                  "send_each_at": [0, int(time.time()) + 3600],
                                  "unique_args": {"identity": "browser-id--name-", "unsafe": "<img src=x onerror=alert(1)>"}})
            raw = ("From: sender@example.test\r\nTo: placeholder@example.test\r\nSubject: Welcome -name-\r\n"
                   "Message-ID: <browser-substitution@example.test>\r\n"
                   f"X-SMTPAPI: {options}\r\nContent-Type: text/plain; charset=utf-8\r\n\r\nHello -name-\r\n").encode()
            job = submit(smtp, raw)
        elif os.environ.get("MIM_DEVLAB_SMTP_API_FIXTURE") == "1":
            now = int(time.time())
            options = json.dumps({"to": ["one@example.test", "two@example.test"], "send_each_at": [now + 3600, now + 7200]})
            raw = ("From: sender@example.test\r\nTo: placeholder@example.test\r\nSubject: Scheduled SMTP browser\r\n"
                   "Message-ID: <browser@example.test>\r\n"
                   f"X-SMTPAPI: {options}\r\n\r\nSynthetic body\r\n").encode()
            job = submit(smtp, raw)
        else:
            job = submit(smtp, message("Scheduled SMTP browser", "browser@example.test", rfc_date(300)))
    pending = request("GET", queue_path)["scheduled"]
    expected_messages = 2 if os.environ.get("MIM_DEVLAB_SMTP_RECIPIENT_VARIABLES_FIXTURE") == "1" else 1 if os.environ.get("MIM_DEVLAB_SMTP_SUBSTITUTIONS_FIXTURE") == "1" else 0
    if len(pending) != 1 or pending[0]["id"] != job or len(request("GET", base + "/messages")["messages"]) != expected_messages:
        raise AssertionError("Scheduled SMTP browser fixture was not queued")
    print(json.dumps({"result": "PASS", "mode": MODE, "check": "SMTP browser seed"}))
    sys.exit(0)
with connect() as plain:
    try:
        submit(plain, message("Invalid scheduled date", "invalid@example.test", "tomorrow"))
    except smtplib.SMTPDataError as error:
        if error.smtp_code != 550:
            raise AssertionError(f"Invalid date returned SMTP {error.smtp_code}") from error
    else:
        raise AssertionError("Invalid scheduled date was accepted")
    submit(plain, message("Immediate SMTP", "immediate@example.test", rfc_date(-60)))
    future = rfc_date(12)
    first = submit(plain, message("Scheduled plaintext", "plain@example.test", future))
    if MODE == "standalone":
        submit(plain, message("Scheduled duplicate", "plain@example.test", future))
    with connect(tls=True) as secure:
        second = submit(secure, message("Scheduled TLS", "tls@example.test", future))
    canceled = submit(plain, message("Scheduled canceled", "cancel@example.test", rfc_date(300)))
    pending = request("GET", queue_path)["scheduled"]
    if not {first, second, canceled}.issubset({item["id"] for item in pending}):
        raise AssertionError("SMTP responses did not identify their queued jobs")
    expected_pending = 4 if MODE == "standalone" else 3
    if len(pending) != expected_pending or len(request("GET", base + "/messages")["messages"]) != 1:
        raise AssertionError("Scheduled SMTP messages appeared early or queue count was incorrect")
    request("DELETE", queue_path + "/" + canceled, expected=204)
    if other and request("GET", other + "/scheduled-emails")["scheduled"]:
        raise AssertionError("Scheduled SMTP crossed environments")
    if token:
        request("DELETE", base + "/tokens/" + token["token"]["id"], expected=204)
        try:
            submit(plain, message("Revoked SMTP", "revoked@example.test", future))
        except smtplib.SMTPException:
            pass
        else:
            raise AssertionError("Revoked SMTP credential queued another message")

deadline = time.monotonic() + 25
while True:
    pending = request("GET", queue_path)["scheduled"]
    records = request("GET", base + "/messages")["messages"]
    if not pending and len(records) >= 3:
        break
    if time.monotonic() > deadline:
        raise AssertionError("Scheduled SMTP worker did not complete")
    time.sleep(.25)
subjects = {record["Subject"]: record for record in records}
if set(subjects) != {"Immediate SMTP", "Scheduled plaintext", "Scheduled TLS"}:
    raise AssertionError("Scheduled SMTP cancellation or duplicate suppression failed")
for subject in ("Scheduled plaintext", "Scheduled TLS"):
    item = subjects[subject]
    path = f"/api/v1/message/{item['ID']}" if MODE == "standalone" else f"{base}/messages/{item['ID']}"
    detail = request("GET", path)
    raw = request("GET", path + "/raw")
    if (detail.get("CaptureMetadata", {}).get("scenario") != "smtp-schedule-runtime"
            or "smtp-schedule-runtime" not in detail.get("Tags", [])
            or not any(address["Address"] == "blind@example.test" for address in detail.get("Bcc", []))
            or b"X-Mailgun-Deliver-By:" not in raw):
        raise AssertionError("Scheduled SMTP lost its headers, metadata, tags or blind recipient")
if MODE == "standalone":
    with connect() as smtp:
        submit(smtp, message("Earlier duplicate", "deleted-before-release@example.test"))
        job = submit(smtp, message("Scheduled after deletion", "deleted-before-release@example.test", rfc_date(8)))
    pending = request("GET", queue_path)["scheduled"]
    records = request("GET", base + "/messages")["messages"]
    earlier = next((item for item in records if item["Subject"] == "Earlier duplicate"), None)
    if not earlier or not any(item["id"] == job for item in pending):
        raise AssertionError("An existing duplicate prevented SMTP scheduling")
    request("DELETE", base + "/messages", {"IDs": [earlier["ID"]]})
    deadline = time.monotonic() + 20
    while True:
        pending = request("GET", queue_path)["scheduled"]
        records = request("GET", base + "/messages")["messages"]
        if not pending and any(item["Subject"] == "Scheduled after deletion" for item in records):
            break
        if time.monotonic() > deadline:
            raise AssertionError("Scheduled SMTP did not capture after its earlier duplicate was deleted")
        time.sleep(.25)
checks = ["plaintext", "verified STARTTLS", "invalid and past dates", "queue and cancellation", "worker", "metadata and Bcc"]
if MODE == "local":
    checks.append("scope and credential revocation")
elif MODE == "standalone":
    checks.append("duplicate suppression at release, including an earlier deleted duplicate")
else:
    checks.append("open workspace routing")
print(json.dumps({"result": "PASS", "mode": MODE, "checks": checks}))
