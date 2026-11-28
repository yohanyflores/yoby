#!/usr/bin/env python3
"""Tests para kroki_url.py."""

import base64
import subprocess
import sys
import unittest
import urllib.parse
import zlib
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parent))
import kroki_url  # noqa: E402


class KrokiUrlTests(unittest.TestCase):
    def test_sin_padding_igual_para_cualquier_largo(self) -> None:
        """Nunca debe emitir '=' al final: editores como VS Code/Antigravity lo codifican a '%3D' y Kroki responde 400."""
        ejemplos = [
            "graph LR; A-->B",
            "graph LR; A-->BC",
            "graph LR; A-->BCD",
            "direction: right\nhost -> target: ssh\n",
        ]
        for fuente in ejemplos:
            with self.subTest(fuente=fuente):
                token = kroki_url.codificar(fuente)
                self.assertNotIn("=", token)
                self.assertNotIn("+", token)
                self.assertNotIn("/", token)

                # Simula lo que hace un cliente que percent-encodea caracteres fuera de RFC 3986 unreserved
                reenviado = urllib.parse.quote(token, safe="-._~")
                self.assertEqual(reenviado, token)

                # Verifica que sigue siendo decodificable reponiendo padding estándar
                padded = token + "=" * (-len(token) % 4)
                original = zlib.decompress(base64.urlsafe_b64decode(padded)).decode("utf-8")
                self.assertEqual(original, fuente)

    def test_cli_genera_url_svg_sin_padding(self) -> None:
        script = Path(__file__).resolve().parent / "kroki_url.py"
        res = subprocess.run(
            [sys.executable, "-I", str(script), "d2"],
            input="direction: right\na -> b\n",
            text=True,
            capture_output=True,
            check=True,
        )
        url = res.stdout.strip()
        self.assertTrue(url.startswith("https://kroki.io/d2/svg/"))
        self.assertNotIn("=", url)


if __name__ == "__main__":
    unittest.main()
