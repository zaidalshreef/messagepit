"""Verify Prometheus values across real updater intervals and SMTP captures."""
import json
import smtplib
import time
import urllib.request

opener = urllib.request.build_opener(urllib.request.ProxyHandler({}))
origin = "http://127.0.0.1:8025"


def get(url):
    with opener.open(url, timeout=5) as response:
        return response.read()


def sample():
    values = {}
    for line in get("http://127.0.0.1:9090/metrics").decode().splitlines():
        parts = line.split()
        if len(parts) == 2 and not line.startswith("#"):
            values[parts[0]] = float(parts[1])
    return values


def wait_for(predicate, timeout=20):
    deadline = time.monotonic() + timeout
    while time.monotonic() < deadline:
        values = sample()
        if predicate(values):
            return values
        time.sleep(0.2)
    raise RuntimeError("metric updater did not reach the expected state")


def send():
    message = (b"From: sender@example.test\r\nTo: recipient@example.test\r\n"
               b"Message-ID: <synthetic@example.test>\r\nSubject: Synthetic\r\n\r\nSynthetic body\r\n")
    with smtplib.SMTP("127.0.0.1", 1025, timeout=5) as smtp:
        smtp.sendmail("sender@example.test", ["recipient@example.test"], message)


def stored_size(expected_count):
    messages = json.loads(get(origin + "/api/v1/messages?limit=100"))["messages"]
    if len(messages) != expected_count:
        raise RuntimeError("unexpected synthetic mailbox count")
    return sum(message["Size"] for message in messages)


initial = sample()
problems = []
if initial["messagepit_uptime_seconds"] > 60:
    problems.append("initial uptime is implausibly large")
send()
first = wait_for(lambda values: values["messagepit_smtp_accepted_total"] >= 1)
if first["messagepit_smtp_accepted_total"] != 1 or first["messagepit_smtp_accepted_size_bytes_total"] != stored_size(1):
    problems.append("first SMTP capture was not counted correctly")
idle = wait_for(lambda values: values["messagepit_uptime_seconds"] > first["messagepit_uptime_seconds"])
if idle["messagepit_smtp_accepted_total"] != first["messagepit_smtp_accepted_total"] or idle["messagepit_smtp_accepted_size_bytes_total"] != first["messagepit_smtp_accepted_size_bytes_total"]:
    problems.append("SMTP counters increased during an idle refresh")
if problems:
    raise RuntimeError("; ".join(problems))
send()
second = wait_for(lambda values: values["messagepit_smtp_accepted_total"] >= 2)
if second["messagepit_smtp_accepted_total"] != 2 or second["messagepit_smtp_accepted_size_bytes_total"] != stored_size(2):
    raise RuntimeError("second SMTP capture was not counted correctly")
print("PASS: real SMTP captures and idle metric refreshes report correct totals")
