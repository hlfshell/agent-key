"""Exercise the embedded Linux launcher's display setup without a display."""
import io
from contextlib import redirect_stdout
from pathlib import Path
import runpy
import sys
import unittest
from unittest.mock import Mock, patch


class DisplayTest(unittest.TestCase):
    def setUp(self):
        gi = Mock()
        gi.repository.Gtk.Application = object
        with patch.dict(sys.modules, {"gi": gi, "gi.repository": gi.repository}):
            self.desktop = runpy.run_path(str(
                Path(__file__).resolve().parents[1] / "cmd/agentkey/dashboard/desktop.py"))
        self.settings = gi.repository.Gtk.Settings.get_default.return_value
        self.schemas = gi.repository.Gio.SettingsSchemaSource

    def test_invalid_dpi(self):
        for dpi in (-1, 0):
            with self.subTest(dpi=dpi):
                self.settings.reset_mock()
                self.settings.get_property.return_value = dpi
                self.assertIn("fallback", self.desktop["configure_dpi"](self.settings))
                self.settings.set_property.assert_called_once_with("gtk-xft-dpi", 96 * 1024)

    def test_custom_dpi_is_preserved(self):
        self.settings.get_property.return_value = 144 * 1024
        self.assertEqual(self.desktop["configure_dpi"](self.settings), "144 DPI")
        self.settings.set_property.assert_not_called()

    def test_doctor_reports_missing_schema_and_fallback(self):
        self.settings.get_property.return_value = -1
        self.schemas.get_default.return_value = None
        with patch.object(sys, "argv", ["agent-key", "doctor"]), redirect_stdout(io.StringIO()) as output:
            with self.assertRaises(SystemExit) as result:
                self.desktop["prepare_display"]()
        self.assertEqual(result.exception.code, 0)
        self.assertIn("gsettings-desktop-schemas", output.getvalue())
        self.assertIn("96 DPI", output.getvalue())


if __name__ == "__main__":
    unittest.main()
