"""Windows has no Classic (WebView2) interface any more (owner, 2026-12-08):
Setup and the programs carry no WebView2 installer, and the build adds no
WebView2 tag."""
import unittest
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]


class NoWebView2Test(unittest.TestCase):
    def test_setup_carries_no_webview2_installer(self):
        script = (ROOT / 'scripts/installer/windows.nsi').read_text(encoding='utf-8')
        self.assertNotIn('WEBVIEW2', script)
        self.assertNotIn('WebView2Runtime', script)

    def test_build_embeds_no_webview2_installer(self):
        build = (ROOT / 'build.sh').read_text(encoding='utf-8')
        self.assertNotIn('ntk_webview2', build)
        self.assertNotIn('NTK_WEBVIEW2_BOOTSTRAPPER', build)
        self.assertFalse((ROOT / 'cmd/network-toolkit/webview_bootstrapper_embed_windows.go').exists())

    def test_release_downloads_no_webview2_installer(self):
        workflow = (ROOT / '.github/workflows/release.yml').read_text(encoding='utf-8')
        self.assertNotIn('MicrosoftEdgeWebview2Setup', workflow)
        self.assertNotIn('--webview2-bootstrapper', workflow)
        self.assertNotIn('NTK_WEBVIEW2_BOOTSTRAPPER', workflow)


if __name__ == '__main__':
    unittest.main()
