#!/usr/bin/env python3
"""Reproduce legacy client's URI loss without modifying or contacting an application."""
import argparse
import re
import subprocess
import tempfile
from pathlib import Path

ROOT = Path(__file__).resolve().parent.parent
COMMIT = "1737c0adbc855e0bfc535a3140805947c90f6825"
IMAGE = "nexus.lab.home.arpa:8081/docker-registry/mcr.microsoft.com/dotnet/sdk@sha256:2f5eb32870b4c0074a3d5b5191a03553bcab7b74463a76a7c0a5f3ef65c90fe5"
SOURCES = {
    "MIM.Notifcations.Services/SMS/RestSms.cs": "c318616cfc041a0043fad6d184eabefa6665eda8",
    "MIM.Notifcations.Services/SMS/SMSProvider.cs": "541e1ee857b8a2b3493f6904e195446a936a98c6",
    "MIM.Notifcations.Services/SMS/ISMSProvider.cs": "fc64e04864b612164a849ce598832522fa662dab",
    "MIM.Notifcations.Core/Domain/SMSSetting.cs": "96dbcfd57325272d439bcac73b4a7f9426cc2a0b",
}
EXPECTED = {
    "plain": (True, True, False, False),
    "plus": (True, False, False, False),
    "ampersand": (True, False, False, False),
    "fragment": (True, False, False, True),
}
parser = argparse.ArgumentParser(description=__doc__)
parser.add_argument("--application-repository", type=Path, required=True, help="Read-only repository containing the pinned commit")
args = parser.parse_args()
repo = args.application_repository.resolve(strict=True)


def git(*arguments):
    result = subprocess.run(["git", "-C", str(repo), *arguments], stdout=subprocess.PIPE, stderr=subprocess.DEVNULL, check=True)
    return result.stdout


if git("rev-parse", "--verify", COMMIT + "^{commit}").decode().strip() != COMMIT:
    raise SystemExit("Pinned client commit is unavailable")
subprocess.run(["docker", "image", "inspect", IMAGE], stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL, check=True)
with tempfile.TemporaryDirectory(prefix="devlab-legacy-sms-probe-") as temporary:
    root = Path(temporary)
    for path, expected in SOURCES.items():
        if git("rev-parse", COMMIT + ":" + path).decode().strip() != expected:
            raise SystemExit("Pinned client source identity does not match")
        (root / Path(path).name).write_bytes(git("show", COMMIT + ":" + path))
    (root / "Probe.cs").write_bytes((ROOT / "scripts/fixtures/legacy-sms-url-probe.cs").read_bytes())
    (root / "Probe.csproj").write_text(
        '<Project Sdk="Microsoft.NET.Sdk"><PropertyGroup><OutputType>Exe</OutputType>'
        '<TargetFramework>net9.0</TargetFramework><Nullable>disable</Nullable><NoWarn>SYSLIB0014</NoWarn>'
        '<RestoreIgnoreFailedSources>true</RestoreIgnoreFailedSources></PropertyGroup>'
        '<ItemGroup><FrameworkReference Include="Microsoft.AspNetCore.App" /></ItemGroup></Project>', encoding="utf-8"
    )
    (root / "Stubs.cs").write_text(
        "namespace MIM.Notifcations.Core { public class ParentEntity {} public class ConsumerApp {} "
        "public static class IOC { public static T Resolve<T>() => default(T); } }\n"
        "namespace MIM.Notifcations.Core.Data { public class Placeholder {} }\n"
        "namespace MIM.Notifcations.Services { public interface IUnitOfWork { FakeLogger Logger { get; } } "
        "public class FakeLogger { public void Error(string message) {} } }\n", encoding="utf-8"
    )
    command = ["docker", "run", "--rm", "--pull=never", "--network", "none", "-v", str(root) + ":/probe", "-w", "/probe",
               "-e", "DOTNET_CLI_HOME=/tmp/dotnet-home", "-e", "DOTNET_CLI_TELEMETRY_OPTOUT=1", "-e", "DOTNET_NOLOGO=1",
               IMAGE, "dotnet", "run", "--project", "/probe/Probe.csproj", "--verbosity", "quiet"]
    result = subprocess.run(command, stdout=subprocess.PIPE, stderr=subprocess.PIPE, text=True, timeout=60)
    if result.returncode:
        raise SystemExit("Synthetic fixture failed; raw output was suppressed to protect URL data")
    seen = {}
    for line in result.stdout.splitlines():
        match = re.fullmatch(r"RESULT (plain|plus|ampersand|fragment) (True|False) (True|False) (True|False) (True|False)", line)
        if match:
            label = match.group(1)
            if label in seen:
                raise SystemExit("Duplicate fixture result")
            seen[label] = tuple(value == "True" for value in match.groups()[1:])
    if seen != EXPECTED:
        raise SystemExit("Probe did not reproduce the expected results; no raw URLs were printed")
    for label, (returned, message_matches, recipient_matches, recipient_missing) in seen.items():
        print(f"{label}: client_returned={returned}, message_matches={message_matches}, recipient_matches={recipient_matches}, recipient_missing={recipient_missing}")
    print("PASS: synthetic client data-loss reproduction; this is not adapter or deployment acceptance")
