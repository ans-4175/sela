"""Compiled CLI smoke: synthetic private state only; no login/keyring/provider calls."""
import argparse
import json
import os
from pathlib import Path
import subprocess
import tempfile


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--build", action="store_true")
    parser.add_argument("--binary", type=Path)
    parser.add_argument("--expected-version")
    args = parser.parse_args()
    repo = Path(__file__).resolve().parent.parent
    binary = (args.binary or repo / "bin" / ("sela.exe" if os.name == "nt" else "sela")).resolve()
    if args.build:
        binary.parent.mkdir(parents=True, exist_ok=True)
        subprocess.run(["go", "build", "-trimpath", "-o", str(binary), "./cmd/sela"], cwd=repo, check=True)
    with tempfile.TemporaryDirectory(prefix="sela-smoke-") as temp:
        root = Path(temp).resolve()
        if os.name != "nt":
            root.chmod(0o700)
        env = {**os.environ, "HOME": str(root), "USERPROFILE": str(root), "XDG_CONFIG_HOME": str(root / "config")}

        def run(*argv, error=None):
            result = subprocess.run([str(binary), *argv], cwd=root, env=env, stdin=subprocess.DEVNULL,
                                    capture_output=True, text=True, timeout=15)
            if error:
                assert result.returncode and error in result.stderr, (argv, result.stderr)
                return None
            assert result.returncode == 0, (argv, result.stderr)
            return result.stdout

        assert "--user-approval" in run("--help")
        assert "mail attachment --account ALIAS" in run("--help")
        assert "mail attachment" in run("--skill", "gmail")
        for topic in [None, "gmail", "calendar", "contacts", "drive", "sheets", "docs", "workflows", "safety", "doctor", "availability", "brief", "thread"]:
            assert len(run("--skill", *([topic] if topic else []))) > 100
        metadata = json.loads(run("version"))
        assert metadata["version"] and metadata["commit"] and metadata["platform"]
        if args.expected_version:
            assert metadata["version"] == args.expected_version
        scopes = json.loads(run("auth", "scopes"))
        assert scopes["granted"] is False and len(scopes["default"]) == 6
        assert scopes["drive_write_opt_in"] == "https://www.googleapis.com/auth/drive"
        assert scopes["drive_write_opt_in"] not in scopes["default"]
        assert scopes["sheets_opt_in"] == "https://www.googleapis.com/auth/spreadsheets" and scopes["docs_opt_in"] == "https://www.googleapis.com/auth/documents"
        assert scopes["sheets_opt_in"] not in scopes["default"]
        diagnostic = json.loads(run("doctor"))
        assert diagnostic["credential_checked"] is False and diagnostic["network_used"] is False
        assert diagnostic["refresh_attempted"] is False
        run("mail", "thread", "--account", "missing", "--id", "../invalid", error="thread ID")
        run("mail", "thread", "--account", "missing", "--id", "thread1", "--limit", "21", error="limit 1-20")
        run("brief", "--account", "missing", "--file", str(root / "absent.json"), error="cannot open")
        run("calendar", "availability", "--account", "missing", "--file", str(root / "absent.json"), error="cannot open")
        assert not (root / "config").exists(), "discovery/invalid reads wrote state"
        run("mail", "search", "--account", "missing", error="explicit query")
        run("drive", "read", "--account", "missing", "--id", "id1", "--format", "pdf", error="requires explicit --out")
        run("mail", "attachment", "--account", "missing", "--id", "m1", "--part", "1", error="requires explicit --out")
        run("mail", "attachment", "--account", "missing", "--id", "m1", "--part", "1", "--out", "relative.pdf", error="clean absolute")
        run("mail", "attachment", "--account", "missing", "--id", "m1", "--part", "../1", "--out", str(root / "b.pdf"), error="part ID")
        run("sheets", "read", "--account", "missing", "--id", "sheet1", "--range", "A1:B2", error="A1 block")
        run("sheets", "read", "--account", "missing", "--id", "sheet1", error="exactly one of --range or --tab")
        run("sheets", "read", "--account", "missing", "--id", "sheet1", "--range", "Tab!A1:B2", "--tab", "Tab", error="exactly one of --range or --tab")
        run("sheets", "write", "--account", "missing", error="unsupported")
        run("sheets", "preview", "--account", "missing", "--action", "delete", "--file", str(root / "x.json"), error="create|add-tab|set|append|format")
        run("docs", "preview", "--account", "missing", "--action", "delete", "--file", str(root / "x.json"), error="insert|replace-all|format|add-table-rows")
        run("sheets", "preview", "--account", "missing", "--action", "set", error="--file")
        assert "sheets preview --account ALIAS --action create|add-tab|set|append|format" in run("--help")
        assert "plan approve" in run("--skill", "sheets") and "revision" in run("--skill", "docs")
        run("docs", "read", "--account", "missing", "--id", "../doc", error="document ID")
        run("drive", "get", "--account", "missing", "--id", "../bad", error="file ID")
        run("plan", "approve", "--account", "missing", "--id", "a" * 32, error="--user-approval")
        if os.name == "nt":
            run("account", "add", "--name", "fixture", "--email", "person@example.test", error="Windows private storage is not enabled")
        else:
            run("account", "add", "--name", "fixture", "--email", "person@example.test")
            file = root / "mail.json"
            file.write_text(json.dumps({"to": ["guest@example.test"], "subject": "Synthetic fixture", "body": "fixture"}))
            file.chmod(0o600)
            plan = json.loads(run("mail", "preview", "--account", "fixture", "--action", "send", "--file", str(file)))
            pid, digest = plan["scope"]["id"], plan["sha256"]
            run("plan", "execute", "--account", "fixture", "--id", pid, error="must be approved")
            run("plan", "approve", "--account", "fixture", "--id", pid, "--hash", "0" * 64,
                "--user-approval", "Synthetic fixture consent", error="does not match")
            approved = json.loads(run("plan", "approve", "--account", "fixture", "--id", pid, "--hash", digest,
                                     "--user-approval", "Synthetic fixture consent", "--approval-ref", "CI fixture"))
            assert approved["state"] == "approved" and approved["approval"]["plan_sha256"] == digest
            assert approved["approval"]["method"] == "agent_attested_chat" and "attempted_at" not in approved
            assert not (root / "config" / "sela" / "connections").exists()
    print("PASS compiled discovery/local guards; no live Google or credential-store validation")


if __name__ == "__main__":
    main()
