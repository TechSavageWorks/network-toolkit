import struct
import unittest
from pathlib import Path

from release_provenance import unsigned_image, fingerprint


class ReleaseTrustTest(unittest.TestCase):
    def test_certificate_is_the_only_allowed_append(self):
        image = bytearray(512)
        struct.pack_into('<I', image, 60, 128)
        image[128:132] = b'PE\0\0'
        image[152:154] = b'\x0b\x02'
        signed = image + bytes(16)
        struct.pack_into('<II', signed, 152+112+32, len(image), 16)
        struct.pack_into('<I', signed, 152+64, 1234)
        self.assertEqual(unsigned_image(signed), unsigned_image(image))
        signed[400] = 1
        self.assertNotEqual(fingerprint([signed], []), fingerprint([image], []))
        with self.assertRaises((ValueError, RuntimeError)):
            unsigned_image(signed + bytes(8))

    def test_workflow_guards(self):
        workflow = (Path(__file__).resolve().parents[1] / '.github/workflows/release.yml').read_text(encoding='utf8')
        for forbidden in ['@v', 'dotnet tool install', 'choco install', 'index.json']:
            self.assertNotIn(forbidden, workflow)
        for mode in ['record', 'before-sign', 'signed', 'publish']:
            self.assertIn('release_provenance.py ' + mode, workflow)
        self.assertIn('needs.windows-setup.outputs.verified', workflow)
