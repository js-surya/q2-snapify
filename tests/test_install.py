"""Exercise card installation and recovery without touching a real device."""
from pathlib import Path
import shutil
import subprocess
import tempfile
import unittest

SOURCE = Path(__file__).resolve().parents[1]


class CardInstallation(unittest.TestCase):
    def setUp(self):
        self.temp = tempfile.TemporaryDirectory(prefix="snapify install ")
        self.addCleanup(self.temp.cleanup)
        self.root = Path(self.temp.name) / "Q2 card with spaces"
        self.app = self.root / ".snapify"
        self.spotify = self.root / ".spotify"
        self.app.mkdir(parents=True)
        self.spotify.mkdir()
        (self.root / ".vault").mkdir()
        (self.root / ".vault/q2app").write_text("name=Vault\n")
        for name in ("install.sh", "restore.sh", "run", "spotify-run", "q2app"):
            shutil.copyfile(SOURCE / "card" / name, self.app / name)
        (self.app / "q2-snapify").write_bytes(b"new adapter binary")
        self.original = {name: ("original " + name).encode() for name in ("librespot", "run", "aplay.sh")}
        for name, content in self.original.items():
            (self.spotify / name).write_bytes(content)
        (self.spotify / "cache").mkdir()
        (self.spotify / "cache/session").write_bytes(b"private session fixture")
        (self.app / "settings.json").write_text('{"server":"example.test:1704"}\n')

    def run_script(self, name, expected=0):
        result = subprocess.run(["sh", str(self.app / name), str(self.root)], capture_output=True, text=True)
        self.assertEqual(result.returncode, expected, result.stderr)
        return result

    def test_install_update_and_restore_preserve_original_and_session(self):
        self.run_script("install.sh")
        for name, content in self.original.items():
            self.assertEqual((self.app / "spotify-backup" / name).read_bytes(), content)
        self.assertEqual((self.app / "q2-catalog").read_bytes(), self.original["librespot"])
        self.assertEqual((self.spotify / "run").read_bytes(), (self.app / "spotify-run").read_bytes())
        # Simulate the adapter having replaced the live binary during Encore use.
        (self.spotify / "librespot").write_bytes(b"previous adapter binary")
        (self.app / "encore-enabled").write_text("encore\n")
        self.run_script("install.sh")
        self.assertEqual((self.app / "spotify-backup/librespot").read_bytes(), self.original["librespot"])
        self.run_script("restore.sh")
        for name, content in self.original.items():
            self.assertEqual((self.spotify / name).read_bytes(), content)
        self.assertFalse((self.spotify / "snapify-adapter").exists())
        self.assertFalse((self.app / "encore-enabled").exists())
        self.assertEqual((self.spotify / "cache/session").read_bytes(), b"private session fixture")
        self.assertIn("example.test", (self.app / "settings.json").read_text())

    def test_missing_vault_refuses_before_modifying_spotify(self):
        (self.root / ".vault/q2app").unlink()
        self.run_script("install.sh", expected=1)
        self.assertEqual((self.spotify / "run").read_bytes(), self.original["run"])
        self.assertFalse((self.app / "spotify-backup").exists())

    def test_incomplete_backup_refuses_install_and_restore(self):
        backup = self.app / "spotify-backup"
        backup.mkdir()
        (backup / "librespot").write_bytes(b"only part of a backup")
        self.run_script("install.sh", expected=1)
        self.run_script("restore.sh", expected=1)
        self.assertEqual((self.spotify / "run").read_bytes(), self.original["run"])

    def test_existing_adapter_without_backup_is_not_backed_up_as_original(self):
        (self.spotify / "snapify-adapter").touch()
        self.run_script("install.sh", expected=1)
        self.assertFalse((self.app / "spotify-backup").exists())

    def test_changed_original_backup_is_not_installed_or_restored(self):
        self.run_script("install.sh")
        (self.app / "spotify-backup/librespot").write_bytes(b"damaged original")
        current_launcher = (self.spotify / "run").read_bytes()
        self.run_script("install.sh", expected=1)
        self.run_script("restore.sh", expected=1)
        self.assertEqual((self.spotify / "run").read_bytes(), current_launcher)


if __name__ == "__main__":
    unittest.main()
