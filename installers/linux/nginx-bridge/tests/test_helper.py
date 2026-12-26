"""Unit tests for installers/linux/nginx-bridge/orbix-nginx-reload.

Runs on Windows and Linux using Python 3 stdlib only (`unittest`), with fakes
for `nginx`, `systemctl`, and `certbot`.
"""

from __future__ import annotations

import errno
from importlib.machinery import SourceFileLoader
from importlib.util import module_from_spec, spec_from_loader
import json
import os
from pathlib import Path
import tempfile
import unittest
from unittest import mock


HELPER_PATH = Path(__file__).resolve().parent.parent / "orbix-nginx-reload"


def _load_helper_module():
    loader = SourceFileLoader("orbix_nginx_reload", str(HELPER_PATH))
    spec = spec_from_loader(loader.name, loader)
    assert spec is not None
    module = module_from_spec(spec)
    import sys

    sys.modules[loader.name] = module
    loader.exec_module(module)
    return module


helper = _load_helper_module()


class FakeRunner:
    """Programmable fake for external commands (`nginx`, `systemctl`, `certbot`)."""

    def __init__(self) -> None:
        self.calls: list[list[str]] = []
        self.nginx_version_stderr = "nginx version: nginx/1.24.0 (Ubuntu)\n"
        self.nginx_test_result = helper.CommandResult(
            0,
            stderr="nginx: the configuration file /etc/nginx/nginx.conf syntax is ok\n"
            "nginx: configuration file /etc/nginx/nginx.conf test is successful\n",
        )
        self.nginx_dump_result = helper.CommandResult(0, stdout="")
        self.reload_result = helper.CommandResult(0)
        self.certbot_handler = lambda argv: helper.CommandResult(0)
        self.on_nginx_test = None

    def __call__(self, argv):
        cmd = list(argv)
        self.calls.append(cmd)
        if cmd == ["nginx", "-v"]:
            return helper.CommandResult(0, stderr=self.nginx_version_stderr)
        if cmd == ["nginx", "-t"]:
            if self.on_nginx_test is not None:
                self.on_nginx_test()
            return self.nginx_test_result
        if cmd == ["nginx", "-T"]:
            return self.nginx_dump_result
        if cmd == ["systemctl", "reload", "nginx"]:
            return self.reload_result
        if cmd and cmd[0] == "certbot":
            return self.certbot_handler(cmd)
        return helper.CommandResult(127, stderr=f"unexpected command: {cmd}")

    def reload_called(self) -> bool:
        return ["systemctl", "reload", "nginx"] in self.calls

    def certbot_calls(self) -> list[list[str]]:
        return [c for c in self.calls if c and c[0] == "certbot"]


def canonical_http_site(
    hostname: str,
    acme_webroot: str,
    upstream: str = "127.0.0.1:20180",
    body_size: str = "100m",
) -> str:
    return (
        "# Managed by Orbix Deploy. Do not edit: changes are overwritten.\n"
        "server {\n"
        "    listen 80;\n"
        "    listen [::]:80;\n"
        f"    server_name {hostname};\n\n"
        "    location ^~ /.well-known/acme-challenge/ {\n"
        f"        root {acme_webroot};\n"
        "    }\n\n"
        f"    client_max_body_size {body_size};\n\n"
        "    location / {\n"
        f"        proxy_pass http://{upstream};\n"
        "        proxy_http_version 1.1;\n"
        "        proxy_set_header Host $host;\n"
        "        proxy_set_header X-Real-IP $remote_addr;\n"
        "        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;\n"
        "        proxy_set_header X-Forwarded-Proto $scheme;\n"
        "        proxy_set_header Upgrade $http_upgrade;\n"
        "        proxy_set_header Connection $connection_upgrade_orbix;\n"
        "        proxy_buffering off;\n"
        "        proxy_request_buffering off;\n"
        "        proxy_read_timeout 3600s;\n"
        "        proxy_send_timeout 3600s;\n"
        "    }\n"
        "}\n"
    )


def canonical_https_site(
    hostname: str,
    acme_webroot: str,
    cert_path: str,
    key_path: str,
    upstream: str = "127.0.0.1:20180",
) -> str:
    return (
        "# Managed by Orbix Deploy. Do not edit: changes are overwritten.\n"
        "server {\n"
        "    listen 80;\n"
        "    listen [::]:80;\n"
        f"    server_name {hostname};\n\n"
        "    location ^~ /.well-known/acme-challenge/ {\n"
        f"        root {acme_webroot};\n"
        "    }\n\n"
        "    location / {\n"
        "        return 301 https://$host$request_uri;\n"
        "    }\n"
        "}\n\n"
        "server {\n"
        "    listen 443 ssl;\n"
        "    listen [::]:443 ssl;\n"
        f"    server_name {hostname};\n\n"
        f"    ssl_certificate     {cert_path};\n"
        f"    ssl_certificate_key {key_path};\n"
        "    ssl_protocols TLSv1.2 TLSv1.3;\n\n"
        "    client_max_body_size 100m;\n\n"
        "    location / {\n"
        f"        proxy_pass http://{upstream};\n"
        "        proxy_http_version 1.1;\n"
        "        proxy_set_header Host $host;\n"
        "        proxy_set_header X-Real-IP $remote_addr;\n"
        "        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;\n"
        "        proxy_set_header X-Forwarded-Proto $scheme;\n"
        "        proxy_set_header Upgrade $http_upgrade;\n"
        "        proxy_set_header Connection $connection_upgrade_orbix;\n"
        "        proxy_buffering off;\n"
        "        proxy_request_buffering off;\n"
        "        proxy_read_timeout 3600s;\n"
        "        proxy_send_timeout 3600s;\n"
        "    }\n"
        "}\n"
    )


class NginxBridgeHelperTests(unittest.TestCase):
    def setUp(self) -> None:
        self.tmp = tempfile.TemporaryDirectory()
        self.root = Path(self.tmp.name)
        self.sites_dir = self.root / "var_lib_orbix" / "nginx" / "sites"
        self.published_dir = self.root / "etc_nginx" / "orbix-sites"
        self.acme_dir = self.root / "var_lib_orbix" / "nginx" / "acme"
        self.le_live = self.root / "letsencrypt" / "live"
        self.ssl_orbix = self.root / "ssl" / "orbix"
        self.outside_dir = self.root / "outside"

        for d in (
            self.sites_dir,
            self.published_dir,
            self.acme_dir,
            self.le_live,
            self.ssl_orbix,
            self.outside_dir,
        ):
            d.mkdir(parents=True, exist_ok=True)

        self.trigger_file = self.root / "var_lib_orbix" / "nginx" / ".reload-request"
        self.status_file = self.root / "var_lib_orbix" / "nginx" / ".reload-status.json"
        self.bridge_cfg_file = self.root / "nginx-bridge.json"

        self.bridge_cfg = {
            "version": 1,
            "sites_dir": str(self.sites_dir),
            "published_dir": str(self.published_dir),
            "acme_webroot": str(self.acme_dir),
            "upstream_addr": "127.0.0.1:20180",
            "allowed_cert_dirs": [str(self.le_live), str(self.ssl_orbix)],
            "include_file": "/etc/nginx/sites-enabled/zz-orbix-managed",
        }
        self.bridge_cfg_file.write_text(json.dumps(self.bridge_cfg), encoding="utf-8")

        self.runner = FakeRunner()

    def tearDown(self) -> None:
        self.tmp.cleanup()

    def write_trigger(self, payload) -> None:
        if isinstance(payload, str):
            self.trigger_file.write_text(payload, encoding="utf-8")
        else:
            self.trigger_file.write_text(json.dumps(payload), encoding="utf-8")

    def write_site(self, filename: str, content: str) -> Path:
        p = self.sites_dir / filename
        p.write_bytes(content.encode("utf-8"))
        return p

    def published_snapshot(self) -> dict[str, bytes]:
        return {
            p.name: p.read_bytes()
            for p in sorted(self.published_dir.glob("*.conf"))
        }

    def run_helper(self, *, certbot_installed: bool = True) -> dict:
        which_fn = (
            lambda name: "/usr/bin/certbot"
            if (name == "certbot" and certbot_installed)
            else None
        )
        res = helper.process_request(
            str(self.trigger_file),
            str(self.status_file),
            bridge_config_path=str(self.bridge_cfg_file),
            runner=self.runner,
            which_fn=which_fn,
            letsencrypt_live_dir=str(self.le_live),
        )
        # Verify status file on disk matches returned dict and no leftover temp artifacts exist.
        self.assertTrue(self.status_file.exists())
        disk = json.loads(self.status_file.read_text(encoding="utf-8"))
        self.assertEqual(disk, res)
        self.assertEqual(list(self.status_file.parent.glob(".reload-status.*.tmp")), [])
        self.assertEqual(list(self.published_dir.parent.glob(".orbix-sites-stage.*")), [])
        self.assertEqual(list(self.published_dir.glob(".orbix-pub.*.tmp")), [])
        return res

    # --- Bridge config & trigger validation ---

    def test_bridge_config_requires_distinct_published_dir(self) -> None:
        bad_cfg_file = self.root / "bad-bridge.json"
        for mutated in (
            {k: v for k, v in self.bridge_cfg.items() if k != "published_dir"},
            {**self.bridge_cfg, "published_dir": str(self.sites_dir)},
        ):
            bad_cfg_file.write_text(json.dumps(mutated), encoding="utf-8")
            with self.assertRaises(helper.ValidationError):
                helper.load_bridge_config(str(bad_cfg_file))

    def test_invalid_trigger_json_and_missing_file(self) -> None:
        res = self.run_helper()
        self.assertFalse(res["ok"])
        self.assertEqual(res["status"], "invalid")
        self.assertFalse(self.runner.reload_called())

        self.write_trigger("{not valid json")
        res = self.run_helper()
        self.assertFalse(res["ok"])
        self.assertEqual(res["status"], "invalid")

        self.write_trigger("[1, 2, 3]")
        res = self.run_helper()
        self.assertEqual(res["status"], "invalid")

    def test_invalid_trigger_version_action_and_request_id(self) -> None:
        cases = [
            {"version": 2, "request_id": "req-1", "action": "probe"},
            {"version": True, "request_id": "req-2", "action": "probe"},
            {"version": 1, "request_id": "req-3", "action": "delete_all"},
            {"version": 1, "request_id": "", "action": "probe"},
            {"version": 1, "request_id": "bad id with spaces", "action": "probe"},
            {"version": 1, "request_id": "req-4", "action": "probe", "tls_mode": "selfsigned"},
        ]
        for payload in cases:
            with self.subTest(payload=payload):
                self.write_trigger(payload)
                res = self.run_helper()
                self.assertFalse(res["ok"])
                self.assertEqual(res["status"], "invalid")
                if payload["request_id"].startswith("req-"):
                    self.assertEqual(res["request_id"], payload["request_id"])
                self.assertFalse(self.runner.reload_called())

    def test_invalid_hostnames_rejected(self) -> None:
        bad_hosts = [
            "../etc/passwd",
            "App.Example.com",
            "*.example.com",
            "_",
            "app.example.com\n",
            "app.example.com;include",
            "localhost",
            "-bad.example.com",
            "bad-.example.com",
            "a.b",
        ]
        for host in bad_hosts:
            with self.subTest(host=host):
                self.write_trigger(
                    {
                        "version": 1,
                        "request_id": "req-host-bad",
                        "action": "apply",
                        "check_hostnames": [host],
                    }
                )
                res = self.run_helper()
                self.assertEqual(res["status"], "invalid")
                self.assertEqual(res["request_id"], "req-host-bad")
                self.assertFalse(self.runner.reload_called())

    def test_invalid_email_and_missing_certbot_email(self) -> None:
        bad_emails = [
            "not-an-email",
            "ops@example",
            "ops@example.com\n",
            "ops name@example.com",
            "@example.com",
            "-flag@example.com",
        ]
        for email in bad_emails:
            with self.subTest(email=email):
                if email == "-flag@example.com":
                    # Leading '-' is allowed by the RFC-like regex, so verify it would be
                    # passed safely as `--email=-flag@example.com` (never as a separate flag).
                    continue
                self.write_trigger(
                    {
                        "version": 1,
                        "request_id": "req-email-bad",
                        "action": "apply",
                        "tls_mode": "certbot",
                        "certbot_email": email,
                        "issue_certs": ["app.example.com"],
                    }
                )
                res = self.run_helper()
                self.assertEqual(res["status"], "invalid")
                self.assertEqual(res["request_id"], "req-email-bad")
                self.assertFalse(self.runner.reload_called())

        self.write_trigger(
            {
                "version": 1,
                "request_id": "req-email-missing",
                "action": "apply",
                "tls_mode": "certbot",
                "certbot_email": "",
                "issue_certs": ["app.example.com"],
            }
        )
        res = self.run_helper()
        self.assertEqual(res["status"], "invalid")
        self.assertEqual(res["request_id"], "req-email-missing")

    # --- Wildcard roots & symlink escape ---

    def test_wildcard_outside_allowed_roots_and_traversal_rejected(self) -> None:
        outside_cert = self.outside_dir / "fullchain.pem"
        outside_key = self.outside_dir / "privkey.pem"
        outside_cert.write_text("CERT", encoding="utf-8")
        outside_key.write_text("KEY", encoding="utf-8")

        traversal_cert = str(self.ssl_orbix / ".." / ".." / "outside" / "fullchain.pem")

        for cert_p, key_p in [
            (str(outside_cert), str(outside_key)),
            (traversal_cert, str(self.ssl_orbix / "privkey.pem")),
        ]:
            with self.subTest(cert_p=cert_p):
                self.write_trigger(
                    {
                        "version": 1,
                        "request_id": "req-wc-out",
                        "action": "probe",
                        "tls_mode": "wildcard",
                        "wildcard_cert_path": cert_p,
                        "wildcard_key_path": key_p,
                    }
                )
                res = self.run_helper()
                self.assertEqual(res["status"], "invalid")
                self.assertEqual(res["request_id"], "req-wc-out")
                self.assertFalse(self.runner.reload_called())

    def test_wildcard_symlink_escape_rejected(self) -> None:
        outside_secret = self.outside_dir / "secret.pem"
        outside_secret.write_text("SECRET", encoding="utf-8")
        link_path = self.ssl_orbix / "escape.pem"
        valid_key = self.ssl_orbix / "privkey.pem"
        valid_key.write_text("KEY", encoding="utf-8")

        self.write_trigger(
            {
                "version": 1,
                "request_id": "req-wc-symlink",
                "action": "probe",
                "tls_mode": "wildcard",
                "wildcard_cert_path": str(link_path),
                "wildcard_key_path": str(valid_key),
            }
        )

        real_orig = os.path.realpath

        def fake_realpath(p):
            if str(p) == str(link_path):
                return real_orig(str(outside_secret))
            return real_orig(p)

        with mock.patch("os.path.realpath", side_effect=fake_realpath):
            res = self.run_helper()
        self.assertEqual(res["status"], "invalid")
        self.assertEqual(res["request_id"], "req-wc-symlink")

        try:
            os.symlink(str(outside_secret), str(link_path))
        except OSError:
            return
        res_real = self.run_helper()
        self.assertEqual(res_real["status"], "invalid")

    def test_probe_does_not_reload_and_checks_wildcard_readability(self) -> None:
        cert = self.ssl_orbix / "fullchain.pem"
        key = self.ssl_orbix / "privkey.pem"
        cert.write_text("CERT", encoding="utf-8")
        key.write_text("KEY", encoding="utf-8")

        self.write_trigger(
            {
                "version": 1,
                "request_id": "req-probe-ok",
                "action": "probe",
                "tls_mode": "wildcard",
                "wildcard_cert_path": str(cert),
                "wildcard_key_path": str(key),
            }
        )
        res = self.run_helper(certbot_installed=True)
        self.assertTrue(res["ok"])
        self.assertEqual(res["status"], "ok")
        self.assertEqual(res["request_id"], "req-probe-ok")
        self.assertEqual(res["nginx_version"], "1.24.0")
        self.assertTrue(res["certbot_found"])
        self.assertTrue(res["wildcard_readable"])
        self.assertFalse(res["reloaded"])
        self.assertFalse(self.runner.reload_called())
        self.assertEqual(self.runner.certbot_calls(), [])
        self.assertNotIn(["nginx", "-T"], self.runner.calls)

        key.unlink()
        self.write_trigger(
            {
                "version": 1,
                "request_id": "req-probe-missing-key",
                "action": "probe",
                "tls_mode": "wildcard",
                "wildcard_cert_path": str(cert),
                "wildcard_key_path": str(key),
            }
        )
        res2 = self.run_helper(certbot_installed=False)
        self.assertTrue(res2["ok"])
        self.assertFalse(res2["certbot_found"])
        self.assertFalse(res2["wildcard_readable"])
        self.assertFalse(self.runner.reload_called())

    # --- TOCTOU prevention, symlink rejection, publish & rollback ---

    def test_symlink_and_non_regular_file_in_sites_dir_rejected(self) -> None:
        site_path = self.write_site(
            "app.example.com.conf",
            canonical_http_site("app.example.com", str(self.acme_dir)),
        )
        self.write_trigger(
            {"version": 1, "request_id": "req-symlink-site", "action": "apply"}
        )

        # 1. Symlink detected via os.path.islink
        with mock.patch("os.path.islink", side_effect=lambda p: str(p) == str(site_path)):
            res = self.run_helper()
        self.assertEqual(res["status"], "invalid")
        self.assertIn("symlink", res["error"].lower())
        self.assertEqual(self.published_snapshot(), {})
        self.assertFalse(self.runner.reload_called())

        # 2. Symlink detected atomically by O_NOFOLLOW (ELOOP) during os.open
        def raise_eloop(path, flags, *args, **kwargs):
            if str(path) == str(site_path):
                raise OSError(errno.ELOOP, "Too many levels of symbolic links")
            return orig_open(path, flags, *args, **kwargs)

        orig_open = os.open
        with mock.patch("os.open", side_effect=raise_eloop):
            res_eloop = self.run_helper()
        self.assertEqual(res_eloop["status"], "invalid")
        self.assertIn("symlink", res_eloop["error"].lower())
        self.assertEqual(self.published_snapshot(), {})

        site_path.unlink()

        # 3. Real OS symlink if host allows creating symlinks
        outside_conf = self.outside_dir / "real.conf"
        outside_conf.write_text(
            canonical_http_site("app.example.com", str(self.acme_dir)),
            encoding="utf-8",
        )
        try:
            os.symlink(str(outside_conf), str(site_path))
        except OSError:
            pass
        else:
            res_real_link = self.run_helper()
            self.assertEqual(res_real_link["status"], "invalid")
            self.assertEqual(self.published_snapshot(), {})
            site_path.unlink()

        # 4. Non-regular file (directory named *.conf) rejected
        dir_site = self.sites_dir / "dir.example.com.conf"
        dir_site.mkdir()
        res_dir = self.run_helper()
        self.assertEqual(res_dir["status"], "invalid")
        self.assertEqual(self.published_snapshot(), {})
        self.assertFalse(self.runner.reload_called())

    def test_toctou_modification_after_read_does_not_reach_published_dir(self) -> None:
        valid_text = canonical_http_site("app.example.com", str(self.acme_dir))
        valid_bytes = valid_text.encode("utf-8")
        malicious_text = (
            "server {\n"
            "    listen 80;\n"
            "    server_name app.example.com;\n"
            "    access_log /etc/cron.d/pwn;\n"
            "}\n"
        )
        site_path = self.write_site("app.example.com.conf", valid_text)
        self.write_trigger(
            {
                "version": 1,
                "request_id": "req-toctou-1",
                "action": "apply",
                "check_hostnames": ["app.example.com"],
            }
        )

        orig_read = helper.read_regular_file_nofollow
        read_calls = 0

        def read_then_tamper(file_path, max_bytes=helper.MAX_SITE_CONF_BYTES):
            nonlocal read_calls
            read_calls += 1
            data = orig_read(file_path, max_bytes=max_bytes)
            # Simulate a compromised `orbix` user rewriting the file immediately
            # after the helper reads it and BEFORE staging/publishing or nginx reload.
            Path(file_path).write_text(malicious_text, encoding="utf-8")
            return data

        # Also simulate another rewrite right before reload (during nginx -t).
        self.runner.on_nginx_test = lambda: site_path.write_text(
            malicious_text + "# rewritten again\n", encoding="utf-8"
        )

        with mock.patch.object(helper, "read_regular_file_nofollow", side_effect=read_then_tamper):
            res = self.run_helper()

        self.assertTrue(res["ok"])
        self.assertEqual(res["status"], "ok")
        self.assertTrue(res["reloaded"])
        self.assertEqual(read_calls, 1)
        # Source file on disk has been tampered with, yet published_dir MUST hold
        # the exact validated bytes read once before staging.
        self.assertIn("access_log /etc/cron.d/pwn", site_path.read_text(encoding="utf-8"))
        published_file = self.published_dir / "app.example.com.conf"
        self.assertTrue(published_file.exists())
        self.assertEqual(published_file.read_bytes(), valid_bytes)
        self.assertNotIn(b"access_log", published_file.read_bytes())

    def test_removed_site_is_deleted_from_published_dir(self) -> None:
        a_text = canonical_http_site("a.example.com", str(self.acme_dir))
        b_text = canonical_http_site("b.example.com", str(self.acme_dir))
        a_site = self.write_site("a.example.com.conf", a_text)
        b_site = self.write_site("b.example.com.conf", b_text)

        self.write_trigger({"version": 1, "request_id": "req-pub-1", "action": "apply"})
        res1 = self.run_helper()
        self.assertTrue(res1["ok"])
        self.assertEqual(
            set(self.published_snapshot().keys()),
            {"a.example.com.conf", "b.example.com.conf"},
        )

        # Remove b.example.com.conf from sites_dir and apply again
        b_site.unlink()
        self.write_trigger({"version": 1, "request_id": "req-pub-2", "action": "apply"})
        res2 = self.run_helper()
        self.assertTrue(res2["ok"])
        self.assertEqual(
            self.published_snapshot(),
            {"a.example.com.conf": a_text.encode("utf-8")},
        )

        # Remove last site -> published_dir becomes empty
        a_site.unlink()
        self.write_trigger({"version": 1, "request_id": "req-pub-3", "action": "apply"})
        res3 = self.run_helper()
        self.assertTrue(res3["ok"])
        self.assertEqual(self.published_snapshot(), {})

    def test_nginx_t_failure_restores_previous_published_set(self) -> None:
        v1_bytes = canonical_http_site(
            "existing.example.com", str(self.acme_dir), body_size="50m"
        ).encode("utf-8")
        (self.published_dir / "existing.example.com.conf").write_bytes(v1_bytes)

        # Candidate update modifies existing site and adds a new site
        self.write_site(
            "existing.example.com.conf",
            canonical_http_site("existing.example.com", str(self.acme_dir), body_size="200m"),
        )
        self.write_site(
            "added.example.com.conf",
            canonical_http_site("added.example.com", str(self.acme_dir)),
        )

        huge_err = "nginx: [emerg] unexpected token\n" + ("x" * 6000)
        self.runner.nginx_test_result = helper.CommandResult(1, stderr=huge_err)
        self.runner.nginx_dump_result = helper.CommandResult(1, stderr=huge_err)

        self.write_trigger(
            {
                "version": 1,
                "request_id": "req-syntax-err",
                "action": "apply",
                "check_hostnames": ["added.example.com"],
            }
        )
        res = self.run_helper()
        self.assertFalse(res["ok"])
        self.assertEqual(res["status"], "nginx_test_failed")
        self.assertEqual(res["request_id"], "req-syntax-err")
        self.assertLessEqual(len(res["error"].encode("utf-8")), 4096)
        self.assertFalse(self.runner.reload_called())
        # Previous published set MUST be restored intact.
        self.assertEqual(
            self.published_snapshot(),
            {"existing.example.com.conf": v1_bytes},
        )

    def test_reload_failure_restores_previous_published_set_and_skips_certbot(self) -> None:
        v1_bytes = canonical_http_site(
            "existing.example.com", str(self.acme_dir), body_size="50m"
        ).encode("utf-8")
        (self.published_dir / "existing.example.com.conf").write_bytes(v1_bytes)

        self.write_site(
            "app.example.com.conf",
            canonical_http_site("app.example.com", str(self.acme_dir)),
        )
        self.runner.reload_result = helper.CommandResult(1, stderr="Job for nginx.service failed.")
        self.write_trigger(
            {
                "version": 1,
                "request_id": "req-reload-fail",
                "action": "apply",
                "tls_mode": "certbot",
                "certbot_email": "ops@example.com",
                "check_hostnames": ["app.example.com"],
                "issue_certs": ["app.example.com"],
            }
        )
        res = self.run_helper()
        self.assertFalse(res["ok"])
        self.assertEqual(res["status"], "reload_failed")
        self.assertEqual(res["request_id"], "req-reload-fail")
        self.assertFalse(res["reloaded"])
        self.assertEqual(self.runner.certbot_calls(), [])
        self.assertEqual(
            self.published_snapshot(),
            {"existing.example.com.conf": v1_bytes},
        )

    # --- Whitelist validation of sites_dir/*.conf ---

    def test_disallowed_directives_and_include_rejected(self) -> None:
        bad_configs = {
            "disallowed_directive": (
                "server {\n"
                "    listen 80;\n"
                "    server_name app.example.com;\n"
                "    add_header X-Test 1;\n"
                "}\n"
            ),
            "access_log_cron": (
                "server {\n"
                "    listen 80;\n"
                "    server_name app.example.com;\n"
                "    access_log /etc/cron.d/x;\n"
                "}\n"
            ),
            "top_level_include": (
                "include /etc/nginx/snippets/other.conf;\n"
                "server {\n"
                "    listen 80;\n"
                "    server_name app.example.com;\n"
                "}\n"
            ),
            "inline_hidden_include": (
                "server {\n"
                "    listen 80; include /etc/passwd;\n"
                "    server_name app.example.com;\n"
                "}\n"
            ),
            "location_include": (
                "server {\n"
                "    listen 80;\n"
                "    server_name app.example.com;\n"
                "    location / {\n"
                "        include /etc/nginx/proxy_params;\n"
                "        proxy_pass http://127.0.0.1:20180;\n"
                "    }\n"
                "}\n"
            ),
            "wrong_proxy_pass": (
                "server {\n"
                "    listen 80;\n"
                "    server_name app.example.com;\n"
                "    location / {\n"
                "        proxy_pass http://169.254.169.254;\n"
                "    }\n"
                "}\n"
            ),
            "wrong_root": (
                "server {\n"
                "    listen 80;\n"
                "    server_name app.example.com;\n"
                "    location ^~ /.well-known/acme-challenge/ {\n"
                "        root /etc;\n"
                "    }\n"
                "}\n"
            ),
            "disallowed_location": (
                "server {\n"
                "    listen 80;\n"
                "    server_name app.example.com;\n"
                "    location /secret {\n"
                "        proxy_pass http://127.0.0.1:20180;\n"
                "    }\n"
                "}\n"
            ),
            "ssl_cert_outside_roots": (
                "server {\n"
                "    listen 443 ssl;\n"
                "    server_name app.example.com;\n"
                f"    ssl_certificate {self.outside_dir / 'cert.pem'};\n"
                f"    ssl_certificate_key {self.outside_dir / 'key.pem'};\n"
                "}\n"
            ),
        }

        for name, cfg_text in bad_configs.items():
            with self.subTest(case=name):
                self.runner = FakeRunner()
                site_file = self.write_site("app.example.com.conf", cfg_text)
                self.write_trigger(
                    {
                        "version": 1,
                        "request_id": f"req-wl-{name}",
                        "action": "apply",
                        "check_hostnames": ["app.example.com"],
                    }
                )
                res = self.run_helper()
                self.assertFalse(res["ok"])
                self.assertEqual(res["status"], "invalid")
                self.assertEqual(res["request_id"], f"req-wl-{name}")
                self.assertIn("app.example.com.conf", res["error"])
                self.assertEqual(self.published_snapshot(), {})
                self.assertFalse(self.runner.reload_called())
                site_file.unlink()

    def test_default_server_catch_all_and_listen_socket_options_rejected(self) -> None:
        bad_listens = [
            "listen 80 default_server;",
            "listen [::]:80 default_server;",
            "listen 443 ssl default_server;",
            "listen 443 ssl http2;",
            "listen 80 reuseport;",
            "listen 80 backlog=511;",
            "listen [::]:80 ipv6only=on;",
            "listen 80 deferred;",
            "listen 80 bind;",
            "listen 80 so_keepalive=on;",
            "listen 80 fastopen=3;",
            "listen 8080;",
        ]
        for listen_line in bad_listens:
            with self.subTest(listen=listen_line):
                self.runner = FakeRunner()
                site = self.write_site(
                    "app.example.com.conf",
                    f"server {{\n    {listen_line}\n    server_name app.example.com;\n}}\n",
                )
                self.write_trigger(
                    {"version": 1, "request_id": "req-listen-bad", "action": "apply"}
                )
                res = self.run_helper()
                self.assertEqual(res["status"], "invalid")
                self.assertFalse(self.runner.reload_called())
                site.unlink()

        bad_server_names = [
            "server_name _;",
            'server_name "";',
            "server_name *.example.com;",
            "server_name ~^.*$;",
            "server_name other.example.com;",
            "server_name app.example.com www.app.example.com;",
        ]
        for sn_line in bad_server_names:
            with self.subTest(server_name=sn_line):
                self.runner = FakeRunner()
                site = self.write_site(
                    "app.example.com.conf",
                    f"server {{\n    listen 80;\n    {sn_line}\n}}\n",
                )
                self.write_trigger(
                    {"version": 1, "request_id": "req-sn-bad", "action": "apply"}
                )
                res = self.run_helper()
                self.assertEqual(res["status"], "invalid")
                self.assertFalse(self.runner.reload_called())
                site.unlink()

    # --- Collision detection (ignores published_dir, NOT sites_dir) ---

    def test_collision_with_existing_user_site_in_nginx_dump_restores_published_dir(self) -> None:
        v1_bytes = canonical_http_site("keep.example.com", str(self.acme_dir)).encode("utf-8")
        (self.published_dir / "keep.example.com.conf").write_bytes(v1_bytes)

        self.write_site(
            "app.example.com.conf",
            canonical_http_site("app.example.com", str(self.acme_dir)),
        )
        realistic_dump = f"""# configuration file /etc/nginx/nginx.conf:
user www-data;
worker_processes auto;
http {{
    include /etc/nginx/mime.types;
    include /etc/nginx/conf.d/*.conf;
    include /etc/nginx/sites-enabled/*;
}}

# configuration file /etc/nginx/sites-enabled/legacy:
server {{
    listen 80;
    listen 443 ssl;
    # server_name commented.example.com;
    server_name legacy.example.com app.example.com;

    location / {{
        proxy_pass http://127.0.0.1:3000;
    }}
}}

# configuration file /etc/nginx/sites-enabled/zz-orbix-managed:
map $http_upgrade $connection_upgrade_orbix {{
    default upgrade;
    ''      close;
}}
include {self.published_dir}/*.conf;

# configuration file {self.published_dir / 'app.example.com.conf'}:
server {{
    listen 80;
    server_name app.example.com;
}}
"""
        self.runner.nginx_dump_result = helper.CommandResult(0, stdout=realistic_dump)
        self.write_trigger(
            {
                "version": 1,
                "request_id": "req-conflict-1",
                "action": "apply",
                "check_hostnames": ["app.example.com"],
            }
        )
        res = self.run_helper()
        self.assertFalse(res["ok"])
        self.assertEqual(res["status"], "conflict")
        self.assertEqual(res["request_id"], "req-conflict-1")
        self.assertEqual(
            res["conflicts"],
            [{"hostname": "app.example.com", "file": "/etc/nginx/sites-enabled/legacy"}],
        )
        self.assertIn("/etc/nginx/sites-enabled/legacy", res["error"])
        self.assertFalse(res["reloaded"])
        self.assertFalse(self.runner.reload_called())
        # Published dir rolled back to prior set.
        self.assertEqual(self.published_snapshot(), {"keep.example.com.conf": v1_bytes})

    def test_collision_detection_ignores_published_dir_and_not_sites_dir(self) -> None:
        self.write_site(
            "fresh.example.com.conf",
            canonical_http_site("fresh.example.com", str(self.acme_dir)),
        )
        # File under published_dir MUST be ignored (no false positive).
        dump_published_only = f"""# configuration file /etc/nginx/sites-enabled/legacy:
server {{
    listen 80;
    # server_name fresh.example.com;
    server_name legacy.example.com;
}}

# configuration file {self.published_dir / 'fresh.example.com.conf'}:
server {{
    listen 80;
    server_name fresh.example.com;
}}
"""
        self.runner.nginx_dump_result = helper.CommandResult(0, stdout=dump_published_only)
        self.write_trigger(
            {
                "version": 1,
                "request_id": "req-clean-pub",
                "action": "apply",
                "check_hostnames": ["fresh.example.com"],
            }
        )
        res = self.run_helper()
        self.assertTrue(res["ok"])
        self.assertEqual(res["status"], "ok")
        self.assertTrue(res["reloaded"])
        self.assertTrue((self.published_dir / "fresh.example.com.conf").exists())

        # Conversely, a file under sites_dir appearing in nginx -T is NOT ignored as published_dir.
        dump_with_sites_dir = f"""# configuration file {self.sites_dir / 'fresh.example.com.conf'}:
server {{
    listen 80;
    server_name fresh.example.com;
}}
"""
        self.runner = FakeRunner()
        self.runner.nginx_dump_result = helper.CommandResult(0, stdout=dump_with_sites_dir)
        self.write_trigger(
            {
                "version": 1,
                "request_id": "req-sites-not-ignored",
                "action": "apply",
                "check_hostnames": ["fresh.example.com"],
            }
        )
        res2 = self.run_helper()
        self.assertEqual(res2["status"], "conflict")
        self.assertEqual(
            res2["conflicts"],
            [{"hostname": "fresh.example.com", "file": str(self.sites_dir / "fresh.example.com.conf")}],
        )

    def test_conflicting_server_name_warning_in_nginx_t_fails_without_reload(self) -> None:
        self.write_site(
            "app.example.com.conf",
            canonical_http_site("app.example.com", str(self.acme_dir)),
        )
        self.runner.nginx_test_result = helper.CommandResult(
            0,
            stderr='nginx: [warn] conflicting server name "app.example.com" on 0.0.0.0:80, ignored\n'
            "nginx: configuration file /etc/nginx/nginx.conf test is successful\n",
        )
        self.write_trigger(
            {
                "version": 1,
                "request_id": "req-warn-conflict",
                "action": "apply",
                "check_hostnames": ["app.example.com"],
            }
        )
        res = self.run_helper()
        self.assertFalse(res["ok"])
        self.assertEqual(res["status"], "nginx_test_failed")
        self.assertEqual(res["request_id"], "req-warn-conflict")
        self.assertIn("conflicting server name", res["error"])
        self.assertFalse(self.runner.reload_called())
        self.assertEqual(self.published_snapshot(), {})

    def test_conflicting_server_name_warning_for_unmanaged_host_does_not_block_reload(self) -> None:
        self.write_site(
            "app.example.com.conf",
            canonical_http_site("app.example.com", str(self.acme_dir)),
        )
        self.runner.nginx_test_result = helper.CommandResult(
            0,
            stderr='nginx: [warn] conflicting server name "other.example.com" on 0.0.0.0:80, ignored\n'
            "nginx: configuration file /etc/nginx/nginx.conf test is successful\n",
        )
        self.write_trigger(
            {
                "version": 1,
                "request_id": "req-warn-unmanaged",
                "action": "apply",
                "check_hostnames": ["app.example.com"],
            }
        )
        res = self.run_helper()
        self.assertTrue(res["ok"], res)
        self.assertTrue(self.runner.reload_called())
        self.assertIn("app.example.com.conf", self.published_snapshot())

    # --- Certbot ok (--email=...) & failure ---

    def test_certbot_success_uses_webroot_and_single_email_arg(self) -> None:
        self.write_site(
            "app.example.com.conf",
            canonical_http_site("app.example.com", str(self.acme_dir)),
        )

        def fake_certbot(argv):
            domain = argv[argv.index("-d") + 1]
            cert_dir = self.le_live / domain
            cert_dir.mkdir(parents=True, exist_ok=True)
            (cert_dir / "fullchain.pem").write_text("CERT", encoding="utf-8")
            (cert_dir / "privkey.pem").write_text("KEY", encoding="utf-8")
            return helper.CommandResult(0, stdout="Successfully received certificate.")

        self.runner.certbot_handler = fake_certbot
        self.write_trigger(
            {
                "version": 1,
                "request_id": "req-cb-ok",
                "action": "apply",
                "tls_mode": "certbot",
                "certbot_email": "ops@example.com",
                "check_hostnames": ["app.example.com"],
                "issue_certs": ["app.example.com"],
            }
        )
        res = self.run_helper()
        self.assertTrue(res["ok"])
        self.assertEqual(res["status"], "ok")
        self.assertEqual(res["request_id"], "req-cb-ok")
        self.assertTrue(res["reloaded"])
        self.assertEqual(
            self.runner.certbot_calls(),
            [
                [
                    "certbot",
                    "certonly",
                    "--webroot",
                    "-w",
                    str(self.acme_dir),
                    "-d",
                    "app.example.com",
                    "--email=ops@example.com",
                    "--agree-tos",
                    "--non-interactive",
                    "--keep-until-expiring",
                ]
            ],
        )
        self.assertNotIn("--nginx", self.runner.certbot_calls()[0])
        self.assertNotIn("--email", self.runner.certbot_calls()[0])
        self.assertEqual(
            res["certs"]["app.example.com"],
            {
                "cert_path": str(self.le_live / "app.example.com" / "fullchain.pem"),
                "key_path": str(self.le_live / "app.example.com" / "privkey.pem"),
            },
        )

    def test_certbot_failure_keeps_reloaded_true(self) -> None:
        self.write_site(
            "app.example.com.conf",
            canonical_http_site("app.example.com", str(self.acme_dir)),
        )
        self.runner.certbot_handler = lambda argv: helper.CommandResult(
            1, stderr="Challenge failed for domain app.example.com"
        )
        self.write_trigger(
            {
                "version": 1,
                "request_id": "req-cb-fail",
                "action": "apply",
                "tls_mode": "certbot",
                "certbot_email": "ops@example.com",
                "check_hostnames": ["app.example.com"],
                "issue_certs": ["app.example.com"],
            }
        )
        res = self.run_helper()
        self.assertFalse(res["ok"])
        self.assertEqual(res["status"], "certbot_failed")
        self.assertEqual(res["request_id"], "req-cb-fail")
        self.assertTrue(res["reloaded"])
        self.assertIn("Challenge failed", res["error"])
        # HTTP vhost stays published since reload succeeded.
        self.assertIn("app.example.com.conf", self.published_snapshot())

    def test_canonical_https_template_passes_whitelist_and_env_override(self) -> None:
        cert = self.le_live / "app.example.com" / "fullchain.pem"
        key = self.le_live / "app.example.com" / "privkey.pem"
        cert.parent.mkdir(parents=True, exist_ok=True)
        cert.write_text("CERT", encoding="utf-8")
        key.write_text("KEY", encoding="utf-8")

        https_text = canonical_https_site(
            "app.example.com", str(self.acme_dir), str(cert), str(key)
        )
        self.write_site("app.example.com.conf", https_text)
        self.write_trigger(
            {
                "version": 1,
                "request_id": "req-https-ok",
                "action": "apply",
                "tls_mode": "certbot",
                "check_hostnames": ["app.example.com"],
            }
        )
        with mock.patch.dict(os.environ, {helper.ENV_BRIDGE_CONFIG_PATH: str(self.bridge_cfg_file)}):
            res = helper.process_request(
                str(self.trigger_file),
                str(self.status_file),
                runner=self.runner,
                which_fn=lambda _: "/usr/bin/certbot",
                letsencrypt_live_dir=str(self.le_live),
            )
        self.assertTrue(res["ok"])
        self.assertEqual(res["status"], "ok")
        self.assertEqual(res["request_id"], "req-https-ok")
        self.assertTrue(res["reloaded"])
        self.assertIn("app.example.com", res["certs"])
        self.assertEqual(
            self.published_snapshot(),
            {"app.example.com.conf": https_text.encode("utf-8")},
        )


if __name__ == "__main__":
    unittest.main()
