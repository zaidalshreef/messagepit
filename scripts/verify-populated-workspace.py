#!/usr/bin/env python3
"""Create and verify a large synthetic local-account workspace, then destroy it.

The script always starts its own source-mounted container and fresh database.
It has no option to connect to an existing MIM DevLab instance.
"""

import argparse
from concurrent.futures import ThreadPoolExecutor
import http.cookiejar
import json
import shutil
from pathlib import Path
import secrets
import signal
import smtplib
import socket
import subprocess
import tempfile
import time
import urllib.error
import urllib.parse
import urllib.request
from email.message import EmailMessage


ROOT = Path(__file__).resolve().parent.parent
PASSWORD = "synthetic-populated-workspace-password"
ROLES = ("viewer", "developer", "manager", "observer")


class NoRedirect(urllib.request.HTTPRedirectHandler):
    def redirect_request(self, req, fp, code, msg, headers, newurl):
        return None


class Client:
    rate_limit_reported = False

    def __init__(self, origin):
        self.origin = origin
        self.opener = urllib.request.build_opener(
            urllib.request.ProxyHandler({}),
            urllib.request.HTTPCookieProcessor(http.cookiejar.CookieJar()),
            NoRedirect(),
        )

    def request(self, method, path, data=None, headers=None, expected=200):
        url = path if path.startswith("http://") else self.origin + path
        request_headers = {"Origin": self.origin, **(headers or {})}
        if data is not None:
            data = json.dumps(data, ensure_ascii=False).encode()
            request_headers["Content-Type"] = "application/json"
        request = urllib.request.Request(url, data=data, headers=request_headers, method=method)
        try:
            response = self.opener.open(request, timeout=20)
        except urllib.error.HTTPError as error:
            response = error
        with response:
            status, body = response.status, response.read()
        if status != expected:
            raise RuntimeError(f"{method} {urllib.parse.urlsplit(url).path}: HTTP {status}, expected {expected}")
        return json.loads(body) if body and response.headers.get_content_type() == "application/json" else body

    def login(self, username, password=PASSWORD, expected=303):
        form = urllib.parse.urlencode({"username": username, "password": password}).encode()
        request = urllib.request.Request(
            self.origin + "/auth/login", data=form,
            headers={"Origin": self.origin, "Content-Type": "application/x-www-form-urlencoded"}, method="POST",
        )
        for attempt in range(45):
            try:
                response = self.opener.open(request, timeout=20)
            except urllib.error.HTTPError as error:
                response = error
            with response:
                status = response.status
                response.read()
            if status == expected:
                return
            if status != 429:
                raise RuntimeError(f"Synthetic {username} sign-in returned HTTP {status}")
            if attempt == 0 and not Client.rate_limit_reported:
                print("Sign-in rate limit reached; waiting for the existing limiter to refill.", flush=True)
                Client.rate_limit_reported = True
            time.sleep(3.1)
        raise RuntimeError(f"Synthetic {username} sign-in remained rate-limited")


def free_port():
    with socket.socket() as sock:
        sock.bind(("127.0.0.1", 0))
        return sock.getsockname()[1]


def run(command, timeout=60, cwd=ROOT):
    result = subprocess.run(command, cwd=cwd, capture_output=True, text=True, timeout=timeout)
    if result.returncode:
        lines = (result.stdout + "\n" + result.stderr).splitlines()
        detail = next((line.strip() for line in lines if "error" in line.lower() and line.strip() != "### Error"), "")
        detail = detail.replace(PASSWORD, "[synthetic password]")[:240]
        suffix = f": {detail}" if detail else ""
        raise RuntimeError(f"{Path(command[0]).name} {command[1]} failed (exit {result.returncode}){suffix}")
    return result.stdout


def check(condition, message):
    if not condition:
        raise RuntimeError(message)


def seed(admin, capture, smtp_port, groups, projects_per_group, environments_per_project, emails):
    dataset = []
    counters = {
        "users": 1, "groups": 0, "projects": 0, "environments": 0,
        "email": 0, "sms": 0, "webhooks": 0, "mocks": 0,
    }
    admin.request("POST", "/api/v1/local-users", {"username": "outsider", "password": PASSWORD}, expected=201)
    counters["users"] += 1
    for group_number in range(1, groups + 1):
        group = admin.request(
            "POST", "/api/v1/groups", {"name": f"Synthetic group {group_number:02d} فريق"}, expected=201,
        )
        users = {role: f"{role}-{group_number:02d}" for role in ROLES}
        for username in users.values():
            admin.request("POST", "/api/v1/local-users", {"username": username, "password": PASSWORD}, expected=201)
            admin.request("POST", f"/api/v1/groups/{group['id']}/members", {"subject": username}, expected=204)
            counters["users"] += 1
        entry = {"group": group, "users": users, "projects": []}
        counters["groups"] += 1
        for project_number in range(1, projects_per_group + 1):
            name = f"Synthetic G{group_number:02d} P{project_number:02d} مشروع"
            project = admin.request("POST", f"/api/v1/groups/{group['id']}/projects", {"name": name}, expected=201)
            grants = {"manager": "admin"}
            if project_number == 1:
                grants["viewer"] = "viewer"
            if project_number <= 2:
                grants["developer"] = "developer"
            for role, grant in grants.items():
                admin.request(
                    "POST", f"/api/v1/projects/{project['id']}/members",
                    {"subject": users[role], "role": grant}, expected=204,
                )
            default = admin.request("GET", f"/api/v1/projects/{project['id']}/environments")["environments"]
            check(len(default) == 1, "A new project did not have exactly one default environment")
            environments = [default[0]]
            for env_number in range(2, environments_per_project + 1):
                environments.append(admin.request(
                    "POST", f"/api/v1/projects/{project['id']}/environments",
                    {"name": f"QA {env_number:02d} اختبار"}, expected=201,
                ))
            project_entry = {"project": project, "environments": []}
            counters["projects"] += 1
            for env_number, environment in enumerate(environments, 1):
                env_id = environment["id"]
                token = admin.request(
                    "POST", f"/api/v1/environments/{env_id}/tokens",
                    {"name": "Synthetic writer", "role": "developer", "ttl_seconds": 3600}, expected=201,
                )
                marker = f"seed-g{group_number:02d}-p{project_number:02d}-e{env_number:02d}"
                admin.request("POST", f"/api/v1/environments/{env_id}/mock-rules", {
                    "method": "POST", "path": "/synthetic/mock", "status": 202,
                    "content_type": "application/json", "body": json.dumps({"fixture": marker}),
                }, expected=201)
                count = 75 if (group_number, project_number, env_number) == (1, 1, 1) else emails
                personalizations = [
                    {
                        "to": [{"email": f"recipient-{i:03d}@example.test"}],
                        "subject": f"{marker} email {i:03d} تجربة",
                        "custom_args": {"fixture": marker, "sequence": f"{marker}-m{i:03d}"},
                    }
                    for i in range(count)
                ]
                admin.request("POST", capture["email"] + "/v3/mail/send", {
                    "from": {"email": "sender@example.test"}, "personalizations": personalizations,
                    "content": [{"type": "text/plain", "value": f"Synthetic email for {marker}"}],
                }, headers={"Authorization": "Bearer " + token["secret"]}, expected=202)
                smtp_message = EmailMessage()
                smtp_message["From"] = "smtp@example.test"
                smtp_message["To"] = "recipient@example.test"
                smtp_message["Subject"] = f"{marker} SMTP"
                smtp_message.set_content(f"Synthetic SMTP capture for {marker}.")
                with smtplib.SMTP("127.0.0.1", smtp_port, timeout=15) as smtp:
                    smtp.login("mpt_" + token["token"]["id"], token["secret"])
                    smtp.send_message(smtp_message)
                for i in range(2):
                    admin.request(
                        "POST", capture["sms"] + "/msgs/mim", {"msg": f"{marker} code 12345{i}", "numbers": "+15550000001"},
                        headers={"X-API-Key": token["secret"]}, expected=202,
                    )
                    admin.request(
                        "POST", capture["webhook"] + f"/{marker}/{i}", {"fixture": marker, "sequence": i},
                        headers={"Authorization": "Bearer " + token["secret"]}, expected=200,
                    )
                mocked = admin.request(
                    "POST", capture["webhook"] + "/synthetic/mock", {"fixture": marker},
                    headers={"Authorization": "Bearer " + token["secret"]}, expected=202,
                )
                check(mocked == {"fixture": marker}, "An environment received the wrong mock response")
                project_entry["environments"].append({
                    "id": env_id, "name": environment["name"], "marker": marker, "email_count": count + 1,
                })
                counters["environments"] += 1
                counters["email"] += count + 1
                counters["sms"] += 2
                counters["webhooks"] += 3
                counters["mocks"] += 1
            entry["projects"].append(project_entry)
        dataset.append(entry)
        print(f"Seeded synthetic group {group_number}/{groups}.", flush=True)
    admin.request("POST", "/api/v1/local-users", {"username": "cross-user", "password": PASSWORD}, expected=201)
    counters["users"] += 1
    for entry, role in zip(dataset[:2], ("viewer", "developer")):
        admin.request("POST", f"/api/v1/groups/{entry['group']['id']}/members", {"subject": "cross-user"}, expected=204)
        project_id = entry["projects"][0]["project"]["id"]
        admin.request("POST", f"/api/v1/projects/{project_id}/members", {"subject": "cross-user", "role": role}, expected=204)
        entry["cross_role"] = role
    return dataset, counters


def verify_dataset(admin, dataset, counters):
    users = admin.request("GET", "/api/v1/local-users")["users"]
    expected_users = {"admin", "outsider", "cross-user"} | {
        username for entry in dataset for username in entry["users"].values()
    }
    check(
        len(users) == counters["users"] and {user["username"] for user in users} == expected_users,
        "The local user list does not match the seeded dataset",
    )
    first_group = dataset[0]["group"]
    first_project = dataset[0]["projects"][0]["project"]
    first_env = dataset[0]["projects"][0]["environments"][0]
    admin.request("POST", "/api/v1/local-users", {"username": "outsider", "password": PASSWORD}, expected=409)
    admin.request("POST", "/api/v1/groups", {"name": first_group["name"]}, expected=409)
    admin.request("POST", f"/api/v1/groups/{first_group['id']}/projects", {"name": first_project["name"]}, expected=409)
    admin.request("POST", f"/api/v1/projects/{first_project['id']}/environments", {"name": first_env["name"]}, expected=409)
    admin.request(
        "POST", f"/api/v1/projects/{first_project['id']}/members",
        {"subject": "outsider", "role": "viewer"}, expected=400,
    )
    for entry in dataset:
        group_id = entry["group"]["id"]
        members = admin.request("GET", f"/api/v1/groups/{group_id}/members")["members"]
        expected_members = set(entry["users"].values())
        if entry.get("cross_role"):
            expected_members.add("cross-user")
        check(
            {item["subject"] for item in members} == expected_members,
            "Group membership differs from the seeded users",
        )
        projects = admin.request("GET", f"/api/v1/groups/{group_id}/projects")["projects"]
        check(
            {item["id"] for item in projects} == {item["project"]["id"] for item in entry["projects"]},
            "Group project listing differs from the seed",
        )
        for project_index, project_entry in enumerate(entry["projects"]):
            project_id = project_entry["project"]["id"]
            expected_roles = {entry["users"]["manager"]: "admin"}
            if project_index == 0:
                expected_roles[entry["users"]["viewer"]] = "viewer"
            if project_index < 2:
                expected_roles[entry["users"]["developer"]] = "developer"
            if project_index == 0 and entry.get("cross_role"):
                expected_roles["cross-user"] = entry["cross_role"]
            members = admin.request("GET", f"/api/v1/projects/{project_id}/members")["members"]
            check(
                {member["subject"]: member["role"] for member in members} == expected_roles,
                "Project role grants differ from the seed",
            )
            environments = admin.request("GET", f"/api/v1/projects/{project_id}/environments")["environments"]
            check(
                {item["id"] for item in environments} == {item["id"] for item in project_entry["environments"]},
                "Project environments differ from the seed",
            )
            for env_index, env in enumerate(project_entry["environments"]):
                base = f"/api/v1/environments/{env['id']}"
                for kind, expected in (("messages", env["email_count"]), ("sms", 2), ("webhooks", 3)):
                    records = admin.request("GET", f"{base}/{kind}?limit=100")["messages"]
                    check(len(records) == expected, f"{kind} count differs for {env['marker']}")
                    if kind == "messages":
                        check(all(env["marker"] in item["Subject"] for item in records), "Email list crossed environments")
                    elif kind == "sms":
                        check(all(env["marker"] in item["Body"] for item in records), "SMS list crossed environments")
                    else:
                        webhook = admin.request("GET", f"{base}/webhooks/{records[0]['ID']}")
                        check(
                            "authorization" not in {key.lower() for key in webhook["Headers"]},
                            "Captured webhook exposed its credential",
                        )
                rules = admin.request("GET", base + "/mock-rules")["rules"]
                check(
                    len(rules) == 1 and json.loads(rules[0]["body"])["fixture"] == env["marker"],
                    "Mock rules crossed environments",
                )
                query = urllib.parse.quote(env["marker"] + "-m001")
                result = admin.request("GET", f"{base}/messages?query={query}")
                check(
                    result.get("total") == 1 and len(result["messages"]) == 1,
                    "Metadata search did not find its own environment",
                )
                foreign = project_entry["environments"][(env_index + 1) % len(project_entry["environments"])]
                query = urllib.parse.quote(foreign["marker"] + "-m001")
                result = admin.request("GET", f"{base}/messages?query={query}")
                check(result.get("total") == 0 and not result["messages"], "Metadata search crossed environments")
    first = dataset[0]["projects"][0]["environments"][0]
    base = f"/api/v1/environments/{first['id']}/messages"
    first_page = admin.request("GET", base + "?cursor=&limit=50")
    check(
        len(first_page["messages"]) == 50 and first_page.get("next_cursor"),
        "First email page did not provide a continuation",
    )
    second = admin.request("GET", base + "?cursor=" + urllib.parse.quote(first_page["next_cursor"]) + "&limit=50")
    ids = [item["ID"] for item in first_page["messages"] + second["messages"]]
    check(len(ids) == first["email_count"] and len(ids) == len(set(ids)), "Email pagination lost or duplicated records")


def verify_roles(origin, admin, dataset):
    outsider = Client(origin)
    outsider.login("outsider")
    check(not outsider.request("GET", "/api/v1/groups")["groups"], "Ungrouped user saw a group")
    sessions = {}
    for entry in dataset:
        group_id = entry["group"]["id"]
        for role, username in entry["users"].items():
            client = Client(origin)
            client.login(username)
            sessions[(group_id, role)] = client
            groups = client.request("GET", "/api/v1/groups")["groups"]
            check({group["id"] for group in groups} == {group_id}, f"{role} saw the wrong groups")
            actual = client.request("GET", f"/api/v1/groups/{group_id}/projects")["projects"]
            wanted = {
                project["project"]["id"] for i, project in enumerate(entry["projects"])
                if role == "manager" or (role == "viewer" and i == 0) or (role == "developer" and i < 2)
            }
            check({p["id"] for p in actual} == wanted, f"{role} saw the wrong projects")
            for project in entry["projects"]:
                project_id = project["project"]["id"]
                client.request(
                    "GET", f"/api/v1/projects/{project_id}/environments", expected=200 if project_id in wanted else 404,
                )
                for env in project["environments"]:
                    for kind in ("messages", "sms", "webhooks", "mock-rules"):
                        client.request(
                            "GET", f"/api/v1/environments/{env['id']}/{kind}",
                            expected=200 if project_id in wanted else 404,
                        )
            client.request("GET", "/api/v1/local-users", expected=403)
        print(f"Verified four account roles in {entry['group']['name']}.", flush=True)

    first, second = dataset[0], dataset[1]
    viewer = sessions[(first["group"]["id"], "viewer")]
    developer = sessions[(first["group"]["id"], "developer")]
    manager = sessions[(first["group"]["id"], "manager")]
    project = first["projects"][0]["project"]["id"]
    env = first["projects"][0]["environments"][0]["id"]
    other_env = second["projects"][0]["environments"][0]["id"]
    cross = Client(origin)
    cross.login("cross-user")
    check(
        {group["id"] for group in cross.request("GET", "/api/v1/groups")["groups"]}
        == {first["group"]["id"], second["group"]["id"]},
        "The shared user saw the wrong groups",
    )
    for entry in (first, second):
        projects = cross.request("GET", f"/api/v1/groups/{entry['group']['id']}/projects")["projects"]
        check({item["id"] for item in projects} == {entry["projects"][0]["project"]["id"]}, "Shared user saw an ungranted project")
    viewer.request("GET", f"/api/v1/groups/{second['group']['id']}/members", expected=404)
    viewer.request("GET", f"/api/v1/environments/{other_env}/messages", expected=404)
    for client in (viewer, developer):
        client.request("POST", f"/api/v1/projects/{project}/environments", {"name": "Forbidden"}, expected=404)
    mock = {
        "method": "GET", "path": "/synthetic/role-test", "status": 200,
        "content_type": "text/plain", "body": "Synthetic",
    }
    viewer.request("POST", f"/api/v1/environments/{env}/mock-rules", mock, expected=404)
    cross.request("POST", f"/api/v1/environments/{env}/mock-rules", mock, expected=404)
    cross_rule = cross.request("POST", f"/api/v1/environments/{other_env}/mock-rules", mock, expected=201)
    cross.request("DELETE", f"/api/v1/environments/{other_env}/mock-rules/{cross_rule['rule']['id']}", expected=204)
    created = developer.request("POST", f"/api/v1/environments/{env}/mock-rules", mock, expected=201)
    developer.request("DELETE", f"/api/v1/environments/{env}/mock-rules/{created['rule']['id']}", expected=204)
    manager.request("POST", f"/api/v1/projects/{project}/environments", {"name": "Manager-created"}, expected=201)
    manager.request("POST", "/api/v1/groups", {"name": "Forbidden"}, expected=403)
    record = viewer.request("GET", f"/api/v1/environments/{env}/messages?limit=1")["messages"][0]["ID"]
    viewer.request("DELETE", f"/api/v1/environments/{env}/messages/{record}", expected=404)
    developer.request("DELETE", f"/api/v1/environments/{env}/messages/{record}", expected=204)
    viewer.request("GET", f"/api/v1/environments/{env}/messages/{record}", expected=404)
    admin.request("DELETE", f"/api/v1/projects/{project}/members", {"subject": first["users"]["viewer"]}, expected=204)
    viewer.request("GET", f"/api/v1/environments/{env}/messages", expected=404)
    disabled = sessions[(second["group"]["id"], "viewer")]
    admin.request("DELETE", f"/api/v1/local-users/{second['users']['viewer']}", expected=204)
    disabled.request("GET", "/api/v1/me", expected=401)
    group_id = second["group"]["id"]
    members = admin.request("GET", f"/api/v1/groups/{group_id}/members")["members"]
    check(
        second["users"]["viewer"] not in {member["subject"] for member in members},
        "Disabled user retained group membership",
    )
    project_id = second["projects"][0]["project"]["id"]
    members = admin.request("GET", f"/api/v1/projects/{project_id}/members")["members"]
    check(
        second["users"]["viewer"] not in {member["subject"] for member in members},
        "Disabled user retained a project grant",
    )
    removed = sessions[(group_id, "developer")]
    admin.request(
        "DELETE", f"/api/v1/groups/{group_id}/members", {"subject": second["users"]["developer"]}, expected=204,
    )
    for project_entry in second["projects"][:2]:
        removed.request("GET", f"/api/v1/projects/{project_entry['project']['id']}/environments", expected=404)
        members = admin.request("GET", f"/api/v1/projects/{project_entry['project']['id']}/members")["members"]
        check(
            second["users"]["developer"] not in {member["subject"] for member in members},
            "Removing a group member left a project grant",
        )
    cross.request("GET", f"/api/v1/environments/{other_env}/messages")
    admin.request("DELETE", f"/api/v1/groups/{group_id}", expected=409)
    empty = admin.request("POST", "/api/v1/groups", {"name": "Synthetic empty group"}, expected=201)
    admin.request("DELETE", f"/api/v1/groups/{empty['id']}", expected=204)
    admin.request("GET", f"/api/v1/groups/{empty['id']}/members", expected=404)
    replacement = "synthetic-populated-replacement-password"
    admin.request("POST", "/api/v1/local-users/outsider/password", {"password": replacement}, expected=204)
    outsider.request("GET", "/api/v1/me", expected=401)
    outsider.login("outsider", PASSWORD, expected=401)
    outsider.login("outsider", replacement)
    outsider.request("GET", "/api/v1/me")


def verify_service_tokens(admin, capture, dataset):
    first, other = dataset[0]["projects"][0]["environments"][:2]
    env, other_env = first["id"], other["id"]
    base = f"/api/v1/environments/{env}"
    viewer = admin.request(
        "POST", base + "/tokens", {"name": "Synthetic reader", "role": "viewer", "ttl_seconds": 3600}, expected=201,
    )
    headers = {"Authorization": "Bearer " + viewer["secret"]}
    reader = Client(admin.origin)
    records = reader.request("GET", base + "/messages?limit=1", headers=headers)["messages"]
    check(len(records) == 1, "Environment viewer token could not read its capture")
    for kind in ("messages", "sms", "webhooks", "mock-rules"):
        reader.request("GET", f"{base}/{kind}", headers=headers)
        reader.request("GET", f"/api/v1/environments/{other_env}/{kind}", headers=headers, expected=404)
    reader.request("GET", f"/api/v1/environments/{other_env}/messages/{records[0]['ID']}", headers=headers, expected=404)
    reader.request(
        "POST", capture["sms"] + "/msgs/mim", {"msg": "Synthetic rejected", "numbers": "+15550000001"},
        headers={"X-API-Key": viewer["secret"]}, expected=401,
    )
    admin.request("DELETE", base + f"/tokens/{viewer['token']['id']}", expected=204)
    reader.request("GET", base + "/messages", headers=headers, expected=401)


def verify_concurrent_captures(admin, capture, dataset):
    environments = dataset[0]["projects"][0]["environments"][:2]
    writers = []
    for env in environments:
        token = admin.request("POST", f"/api/v1/environments/{env['id']}/tokens", {
            "name": "Synthetic concurrent writer", "role": "developer", "ttl_seconds": 3600,
        }, expected=201)
        writers.append(token["secret"])

    def send(case):
        env_index, kind, sequence = case
        client = Client(admin.origin)
        secret = writers[env_index]
        marker = f"concurrent-{env_index}-{kind}-{sequence}"
        if kind == "email":
            client.request("POST", capture["email"] + "/v3/mail/send", {
                "from": {"email": "sender@example.test"}, "subject": marker,
                "personalizations": [{"to": [{"email": "recipient@example.test"}]}],
                "content": [{"type": "text/plain", "value": marker}],
            }, headers={"Authorization": "Bearer " + secret}, expected=202)
        elif kind == "sms":
            client.request("POST", capture["sms"] + "/msgs/mim", {
                "msg": marker, "numbers": "+15550000001",
            }, headers={"X-API-Key": secret}, expected=202)
        else:
            client.request("POST", capture["webhook"] + "/" + marker, {"fixture": marker},
                           headers={"Authorization": "Bearer " + secret}, expected=200)

    cases = [(env_index, kind, number) for env_index in range(len(environments))
             for kind in ("email", "sms", "webhook") for number in range(8)]
    with ThreadPoolExecutor(max_workers=6) as pool:
        list(pool.map(send, cases))
    for env_index, env in enumerate(environments):
        base = f"/api/v1/environments/{env['id']}"
        for kind, marker_kind, field, expected in (
            ("messages", "email", "Subject", env["email_count"] + 8),
            ("sms", "sms", "Body", 10),
            ("webhooks", "webhook", "Path", 11),
        ):
            records = admin.request("GET", f"{base}/{kind}?limit=100")["messages"]
            check(len(records) == expected, f"Concurrent {kind} captures were lost or crossed environments")
            expected_markers = {f"concurrent-{env_index}-{marker_kind}-{number}" for number in range(8)}
            actual_markers = {record[field].lstrip("/") for record in records if "concurrent-" in record[field]}
            check(actual_markers == expected_markers, f"Concurrent {kind} captures were duplicated or mixed")
    return len(cases)


def browser_check(cli, origin, tmp, artifacts):
    session = "populated-" + secrets.token_hex(5)
    try:
        run([str(cli), "-s=" + session, "open", origin], timeout=60, cwd=tmp)
        output = run(
            [str(cli), "-s=" + session, "run-code", "--filename",
             str(ROOT / "scripts/fixtures/populated-workspace.browser.js")], timeout=120, cwd=tmp,
        )
        check('"result":"PASS"' in output, "Browser fixture did not report PASS")
        if artifacts:
            screenshot = tmp / "populated-mobile.png"
            run([str(cli), "-s=" + session, "screenshot", "--filename", str(screenshot)], timeout=60, cwd=tmp)
            destination = Path(tempfile.mkdtemp(prefix="populated-", dir=artifacts))
            shutil.copy2(screenshot, destination / screenshot.name)
            print(f"Browser screenshot: {destination / screenshot.name}", flush=True)
        print("PASS: populated workspace browser navigation, search and mobile layout.", flush=True)
    finally:
        subprocess.run([str(cli), "-s=" + session, "close"], cwd=tmp, capture_output=True, text=True, timeout=30)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument(
        "--quick", action="store_true", help="Use a smaller dataset while retaining role and pagination checks",
    )
    parser.add_argument("--browser-cli", type=Path, help="Path to the Playwright CLI wrapper for browser checks")
    parser.add_argument("--artifacts-dir", type=Path, help="Existing directory for an optional synthetic browser screenshot")
    parser.add_argument("--module-cache", type=Path, default=ROOT.parent / "messagepit-go-mod")
    parser.add_argument("--build-cache", type=Path, default=ROOT.parent / "messagepit-go-build")
    args = parser.parse_args()
    for path in (args.module_cache, args.build_cache):
        check(path.is_dir(), f"Go cache directory is unavailable: {path}")
    check(shutil.which("docker"), "Docker is unavailable")
    if args.browser_cli:
        check(args.browser_cli.is_file(), "The Playwright CLI wrapper is unavailable")
    if args.artifacts_dir:
        check(
            args.browser_cli and args.artifacts_dir.is_dir(),
            "An existing artifact directory and --browser-cli are required",
        )
    ports = {name: free_port() for name in ("ui", "email", "smtp", "sms", "webhook")}
    check(len(set(ports.values())) == len(ports), "Could not reserve distinct local ports")
    origin = f"http://127.0.0.1:{ports['ui']}"
    capture = {key: f"http://127.0.0.1:{ports[key]}" for key in ("email", "sms", "webhook")}
    name = "mim-devlab-populated-" + secrets.token_hex(5)
    launch_attempted = False

    def terminate(signum, frame):
        raise SystemExit(f"Interrupted by signal {signum}")

    signal.signal(signal.SIGTERM, terminate)
    with tempfile.TemporaryDirectory(prefix="mim-devlab-populated-", dir=ROOT.parent) as directory:
        tmp = Path(directory)
        envfile = tmp / "fixture.env"
        envfile.write_text("\n".join([
            "MP_LOCAL_AUTH=1", f"MP_LOCAL_ADMIN_PASSWORD={PASSWORD}", f"MP_LOCAL_PUBLIC_URL={origin}",
            "MP_ALLOW_INSECURE_HTTP=true", "MP_SMTP_AUTH_ALLOW_INSECURE=true", "MP_MAX_MESSAGES=0",
            "MP_DISABLE_VERSION_CHECK=1", "MP_DATABASE=/state/devlab.db", "GOPROXY=off", "GOSUMDB=off",
        ]) + "\n")
        envfile.chmod(0o600)
        try:
            command = ["docker", "run", "-d", "--pull=never", "--name", name,
                       "--label", "mim-devlab-fixture=populated-workspace", "--env-file", str(envfile)]
            for label, inner in (("ui", 8025), ("email", 8100), ("smtp", 1025), ("sms", 8201), ("webhook", 8300)):
                command += ["-p", f"127.0.0.1:{ports[label]}:{inner}"]
            mounts = (
                (ROOT, "/src", True), (tmp, "/state", False),
                (args.module_cache.resolve(), "/go/pkg/mod", True),
                (args.build_cache.resolve(), "/root/.cache/go-build", False),
            )
            for source, destination, readonly in mounts:
                command += ["--mount", f"type=bind,src={source},dst={destination}" + (",readonly" if readonly else "")]
            command += [
                "-w", "/src", "golang:1.25.14", "go", "run", ".", "--listen", "0.0.0.0:8025",
                "--sendgrid", "0.0.0.0:8100", "--smtp", "0.0.0.0:1025",
                "--oursms", "0.0.0.0:8201", "--webhook", "0.0.0.0:8300",
            ]
            launch_attempted = True
            run(command)
            deadline = time.monotonic() + 90
            inspect_at = time.monotonic()
            while True:
                try:
                    opener = urllib.request.build_opener(urllib.request.ProxyHandler({}))
                    with opener.open(origin + "/readyz", timeout=2) as response:
                        if response.status == 200:
                            break
                except (OSError, urllib.error.URLError):
                    pass
                if time.monotonic() >= deadline:
                    raise RuntimeError("The disposable workspace did not become ready")
                if time.monotonic() >= inspect_at:
                    state = run(["docker", "inspect", "--format", "{{.State.Running}}", name], timeout=10).strip()
                    if state != "true":
                        raise RuntimeError("The disposable workspace exited before becoming ready")
                    inspect_at = time.monotonic() + 2
                time.sleep(0.25)
            admin = Client(origin)
            admin.login("admin")
            scale = (2, 2, 2, 4) if args.quick else (8, 4, 3, 8)
            dataset, counters = seed(admin, capture, ports["smtp"], *scale)
            verify_dataset(admin, dataset, counters)
            print("PASS: counts, environment isolation, metadata search and pagination.", flush=True)
            if args.browser_cli:
                artifacts = args.artifacts_dir.resolve() if args.artifacts_dir else None
                browser_check(args.browser_cli.resolve(), origin, tmp, artifacts)
            else:
                print("SKIP: browser checks (supply --browser-cli).", flush=True)
            concurrent_count = verify_concurrent_captures(admin, capture, dataset)
            print(f"PASS: {concurrent_count} concurrent email, SMS and webhook captures in separate environments.", flush=True)
            verify_service_tokens(admin, capture, dataset)
            verify_roles(origin, admin, dataset)
            print("PASS: local users, project roles, environment access, service tokens and revocation.", flush=True)
            print("Synthetic dataset: " + json.dumps(counters, sort_keys=True), flush=True)
        finally:
            if launch_attempted:
                inspection = subprocess.run(
                    ["docker", "inspect", "--format", "{{.Id}}", name], capture_output=True, text=True, timeout=10,
                )
                if inspection.returncode == 0:
                    result = subprocess.run(["docker", "rm", "-f", name], capture_output=True, text=True, timeout=30)
                    if result.returncode:
                        raise RuntimeError(f"Failed to remove disposable workspace container {name}")
                elif "no such object" not in inspection.stderr.lower():
                    raise RuntimeError(f"Unable to verify cleanup of disposable workspace container {name}")
                print("Cleanup: disposable container and temporary database removed.", flush=True)


if __name__ == "__main__":
    main()
