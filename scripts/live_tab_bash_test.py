"""Offline Bash/Readline smoke test for the literal-prefix + HT contract."""
import os
import select
import shutil
import tempfile
import time
import unittest
from pathlib import Path

if os.name == "posix":
    import pty


@unittest.skipUnless(os.name == "posix" and shutil.which("bash"), "needs a local Bash PTY")
class LiveTabBashTests(unittest.TestCase):
    def test_one_tab_completes_without_running_the_line(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            marker = root / "command-executed"
            command = root / "ntk_fixture_completion"
            command.write_text('#!/bin/sh\n: > "$NTK_MARKER"\n', encoding="utf-8")
            command.chmod(0o700)
            shell = shutil.which("bash")
            env = dict(os.environ, HOME=tmp, HISTFILE="/dev/null", TERM="xterm",
                       PATH=tmp, PS1="fixture@bash:~$ ", INPUTRC="/dev/null",
                       NTK_MARKER=str(marker))
            # Neither inherited startup scripts nor an inherited history/prompt
            # can mutate the fixture's directory or affect its completion.
            for key in ("BASH_ENV", "ENV", "PROMPT_COMMAND", "SHELLOPTS", "BASHOPTS"):
                env.pop(key, None)
            pid, fd = pty.fork()
            if pid == 0:
                os.chdir(tmp)
                os.execve(shell, [shell, "--noprofile", "--norc", "-i"], env)
            try:
                def read_until(needle):
                    data = bytearray()
                    deadline = time.monotonic() + 4
                    while needle not in data and time.monotonic() < deadline:
                        left = max(0, deadline - time.monotonic())
                        ready, _, _ = select.select([fd], [], [], left)
                        if ready:
                            data.extend(os.read(fd, 4096))
                    self.assertIn(needle, data, bytes(data))
                    return bytes(data)

                ready = read_until(b"fixture@bash:~$ ")
                self.assertIn(b"\x1b[?2004h", ready)
                # Exact engine contract: literal bracketed input plus HT,
                # with no Return or newline.
                os.write(fd, b"\x1b[200~ntk_fixture_complet\x1b[201~\t")
                read_until(b"ntk_fixture_completion ")
                self.assertFalse(marker.exists())
            finally:
                os.close(fd)
                os.waitpid(pid, 0)
            self.assertFalse(marker.exists())


if __name__ == "__main__":
    unittest.main()
