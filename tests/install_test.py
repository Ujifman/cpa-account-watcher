"""Exercise install.sh in a temporary tree with a simulated Linux service."""

import hashlib
import os
import platform
import subprocess
import tempfile
import unittest
from pathlib import Path

PLUGIN = "account-watcher"
DATA_KEY = "ACCOUNT_WATCHER_DATA_DIR"
INSTALLER = Path(__file__).resolve().parents[1] / "install.sh"

# Rebuild the process environment from the new drop-in on every start.
SYSTEMCTL = r"""
runuser() { shift 3; "$@"; }
sleep() { :; }
systemctl() {
    if [[ $1 != show ]]; then echo "$1" >>actions; fi
    case "$1" in
        show) echo 42 ;;
        start|restart)
            cp expected-map proc/42/maps
            cp external proc/42/environ
            if [[ -f "$drop" ]]; then
                sed -n 's/^Environment="\(.*\)"$/\1/p' "$drop" | sed 's/%%/%/g' | tr '\n' '\0' >>proc/42/environ
            fi
            cat forced >>proc/42/environ
            ;;
        stop|daemon-reload) ;;
        *) exit 1 ;;
    esac
}
"""


class InstallerTest(unittest.TestCase):
    def setUp(self):
        tree = tempfile.TemporaryDirectory()
        self.addCleanup(tree.cleanup)
        self.root = Path(tree.name)
        self.proc = self.root / "proc/42"
        self.proc.mkdir(parents=True)
        self.cwd = self.root / "work"
        self.cwd.mkdir()
        (self.proc / "cwd").symlink_to(self.cwd)
        (self.root / "run/lock").mkdir(parents=True)
        self.drop = self.root / "etc/systemd/system/cpa.service.d/90-account-watcher.conf"
        (self.root / "forced").touch()
        self.external = self.root / "external"
        self.external.write_bytes(f"HOME={self.root}/home\0".encode())
        (self.proc / "environ").write_bytes(self.external.read_bytes())
        self.config = self.root / "live.yaml"
        self.config.write_text("api-keys: [test]\nplugins:\n  dir: modules\n")
        (self.proc / "cmdline").write_bytes(b"cpa\0--config=../live.yaml\0")
        machine = {"x86_64": 62, "aarch64": 183, "arm64": 183}[platform.machine()]
        lib = b"\x7fELF\x02\x01".ljust(16, b"\0") + bytes([3, 0, machine, 0]) + DATA_KEY.encode()
        (self.root / f"{PLUGIN}.so").write_bytes(lib)
        digest = hashlib.sha256(lib).hexdigest()[:32]
        self.actions = self.root / "actions"
        self.actions.touch()
        self.library = self.cwd / "modules/linux" / {"x86_64": "amd64"}.get(platform.machine(), "arm64") / f"{PLUGIN}.so"
        self.expected_map = self.root / "expected-map"
        self.expected_map.write_text(f"cliproxy-plugin-{PLUGIN}-{digest}.so\n")
        (self.proc / "maps").write_bytes(self.expected_map.read_bytes())
        script = INSTALLER.read_text().replace("[[ $EUID == 0 ]]", "true")
        for path in ("/proc", "/etc/systemd", "/run/lock", "/var/backups"):
            script = script.replace(path, str(self.root) + path)
        # The rollback uses real open descriptors, independent of the simulated service.
        script = script.replace(str(self.root / "proc/self/fd"), "/proc/self/fd")
        self.tmp = self.root / "tmp"
        self.tmp.mkdir()
        (self.root / "install.sh").write_text(SYSTEMCTL + script)

    def install(self, answer="", success=True):
        result = subprocess.run(
            ["bash", "install.sh"], cwd=self.root, input=f"{answer}\ny\n",
            text=True, capture_output=True, timeout=10, env={**os.environ, "TMPDIR": str(self.tmp)},
        )
        self.assertEqual(result.returncode == 0, success, result.stdout + result.stderr)
        self.assertFalse((self.root / "var/backups").exists())
        self.assertEqual(list(self.tmp.iterdir()), [])
        return result.stdout + result.stderr

    def assertAutomatic(self, expected, answer=""):
        self.assertIn(f"Enter — {expected}", self.install(answer))
        self.assertTrue(expected.is_dir())
        self.assertFalse(self.drop.exists())

    def test_enter_uses_plugins_directory(self):
        self.assertAutomatic(self.cwd / "modules/data/account-watcher")
        self.assertTrue(self.library.is_file())
        self.assertEqual(self.actions.read_text(), "")
        self.assertIn("Already installed", self.install())
        self.assertEqual(self.actions.read_text(), "")

    def test_existing_library_upgrade_restarts_without_daemon_reload(self):
        self.install()
        self.library.write_bytes(b"previous version")
        (self.proc / "maps").write_text("previous version")
        self.install()
        self.assertEqual(self.actions.read_text().splitlines(), ["stop", "start"])
        self.assertEqual(self.library.read_bytes(), (self.root / f"{PLUGIN}.so").read_bytes())

    def test_fallback_if_cpa_misses_config_change(self):
        (self.proc / "maps").write_text("")
        self.assertIn("Restarting", self.install())
        self.assertEqual(self.actions.read_text().splitlines(), ["restart"])

    def test_no_yaml_change_needs_restart_when_not_loaded(self):
        self.install()
        (self.proc / "maps").write_text("")
        self.install()
        self.assertEqual(self.actions.read_text().splitlines(), ["stop", "start"])

    def test_explicit_default_and_service_home(self):
        self.config.write_text("api-keys: [test]\nplugins:\n  dir: ' ~/my modules '\n")
        (self.proc / "cmdline").write_bytes(b"cpa\0-config\0../live.yaml\0")
        expected = self.root / "home/my modules/data/account-watcher"
        self.assertAutomatic(expected, f"{expected}/.")

    def test_missing_plugins_dir(self):
        (self.proc / "cmdline").write_bytes(b"cpa\0-config=\0")
        (self.cwd / "config.yaml").write_text("api-keys: [test]\n")
        self.assertAutomatic(self.cwd / "plugins/data/account-watcher")

    def test_configured_plugin_directory(self):
        self.config.write_text(
            f"api-keys: [test]\nplugins:\n  dir: {self.root}/modules\n"
            f"  configs:\n    {PLUGIN}:\n      data-dir: saved\n"
        )
        self.assertAutomatic(self.cwd / "saved")

    def test_custom_path_survives_upgrade_and_can_be_reset(self):
        custom = self.root / "custom 100%"
        self.install(custom)
        self.assertEqual(self.actions.read_text().splitlines(), ["stop", "daemon-reload", "start"])
        self.assertEqual(self.drop.read_text().count("Environment="), 1)
        self.assertIn(f"{DATA_KEY}={custom}%", self.drop.read_text())
        self.assertIn(f"Enter — {custom}", self.install())
        self.assertIn(DATA_KEY, self.drop.read_text())
        default = self.cwd / "modules/data/account-watcher"
        self.install(default)
        self.assertNotIn(DATA_KEY, self.drop.read_text() if self.drop.exists() else "")

    def test_drop_old_redundant_override(self):
        default = self.cwd / "modules/data/account-watcher"
        self.drop.parent.mkdir(parents=True)
        self.drop.write_text(
            '# Managed by Account Watcher\n[Service]\n'
            f'Environment="ACCOUNT_WATCHER_DEFAULT_URL=http://127.0.0.1:8317"\n'
            f'Environment="{DATA_KEY}={default}"\n'
        )
        (self.proc / "environ").write_bytes(f"{DATA_KEY}={default}\0".encode())
        self.assertAutomatic(default)

    def test_refuse_to_overwrite_additions_to_managed_file(self):
        self.drop.parent.mkdir(parents=True)
        original = '# Managed by Account Watcher\n[Service]\nEnvironment="CUSTOM=value"\n'
        self.drop.write_text(original)
        self.assertIn("Move custom settings", self.install(success=False))
        self.assertEqual(self.drop.read_text(), original)

    def test_existing_directory_keeps_its_permissions(self):
        self.cwd.chmod(0o750)
        self.install(self.cwd)
        self.assertEqual(self.cwd.stat().st_mode & 0o777, 0o750)

    def test_external_variable_is_not_duplicated(self):
        self.external.write_bytes(f"{DATA_KEY}=previous\0".encode())
        (self.proc / "environ").write_bytes(self.external.read_bytes())
        self.assertAutomatic(self.cwd / "previous")
        (self.cwd / "previous/settings.json").write_text("{}")
        self.assertIn("Found existing data", self.install(self.root / "other", success=False))

    def test_unexpected_path_after_restart_rolls_back(self):
        original = self.config.read_bytes()
        (self.root / "forced").write_bytes(f"{DATA_KEY}=elsewhere\0".encode())
        self.assertIn("Restoring files", self.install(self.root / "custom", success=False))
        self.assertEqual(self.config.read_bytes(), original)
        self.assertFalse(self.drop.exists())
        self.assertFalse(self.library.exists())

    def test_failed_upgrade_restores_replaced_files_without_backups(self):
        self.install(self.root / "first")
        self.library.write_bytes(b"previous build")
        self.config.write_text("api-keys: [test]\nplugins:\n  enabled: false\n  dir: modules\n")
        self.config.chmod(0o640)
        files = [self.library, self.config, self.drop]
        before = [(p.read_bytes(), p.stat().st_mode) for p in files]
        (self.root / "forced").write_bytes(f"{DATA_KEY}=unexpected\0".encode())
        self.assertIn("Restoring files", self.install(self.root / "second", success=False))
        self.assertEqual(before, [(p.read_bytes(), p.stat().st_mode) for p in files])


if __name__ == "__main__":
    unittest.main()
