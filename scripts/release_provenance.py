"""Join the build, signing and publishing jobs through trusted job outputs."""
import os
from pathlib import Path
import struct
import subprocess
import sys
import tempfile
import zipfile

import github_release as release


def unsigned_image(data):
    """Only the checksum, certificate directory and trailing signature may change."""
    pe = struct.unpack_from('<I', data, 60)[0]
    opt = pe + 24
    release.require(data[pe:pe+4] == b'PE\0\0' and data[opt:opt+2] == b'\x0b\x02', 'Expected PE32+')
    directory = opt + 112 + 8 * 4
    start, length = struct.unpack_from('<II', data, directory)
    if length or start:
        release.require(start >= directory + 8 and length >= 8 and start + length == len(data),
                        'Invalid certificate extent')
        data = data[:start]
    result = bytearray(data)
    result[opt+64:opt+68] = bytes(4)
    result[directory:directory+8] = bytes(8)
    result.extend(bytes(-len(result) % 8))
    return bytes(result)


PROGRAMS = [release.STABLE_EXE, *release.SEPARATE_PROGRAMS]


def fingerprint(windows, linux):
    return release.sha(b''.join(bytes.fromhex(release.sha(unsigned_image(data))) for data in windows)
                       + b''.join(bytes.fromhex(release.sha(data)) for data in linux))


def build_digest(folder):
    return fingerprint([(folder / name).read_bytes() for name in PROGRAMS],
                       [(folder / arch / release.LINUX_EXE).read_bytes() for arch in ['linux-amd64', 'linux-arm64']])


def compare(value, key):
    release.require(os.environ[key] == value, f'Artifact mismatch for {key}')


def output(name, value):
    with open(os.environ['GITHUB_OUTPUT'], 'a', encoding='utf8') as file:
        print(f'{name}={value}', file=file)


def verify_signed(folder):
    version = release.verify(folder, os.environ['RELEASE_TAG'])
    with zipfile.ZipFile(folder / f'Network_Toolkit_{version}_Portable.zip') as archive:
        programs = [archive.read(f'Network_Toolkit_{version}/{name}') for name in PROGRAMS]
    linux = [release.verify_linux(folder / release.linux_archive_name(version, arch), version, arch, machine)
             for arch, machine in release.LINUX_ARCHES]
    compare(fingerprint(programs, linux), 'BUILD_DIGEST')
    with tempfile.TemporaryDirectory() as tmp:
        for name, data in zip(PROGRAMS, programs):
            (Path(tmp) / name).write_bytes(data)
        setup = release.windows_setup_name(version)
        (Path(tmp) / setup).write_bytes((folder / setup).read_bytes())
        script = release.ROOT / 'scripts/check-publisher.ps1'
        for name in [*PROGRAMS, setup]:
            subprocess.run(['pwsh', '-NoProfile', '-File', str(script), '-Files', str(Path(tmp) / name)], check=True)
    output('verified', release.sha((folder / 'SHA256SUMS').read_bytes()))


if __name__ == '__main__':
    mode, location = sys.argv[1:]
    folder = Path(location)
    if mode == 'record':
        output('inputs', build_digest(folder))
    elif mode == 'before-sign':
        compare(build_digest(folder), 'BUILD_DIGEST')
    elif mode == 'signed':
        verify_signed(folder)
    elif mode == 'publish':
        compare(release.sha((folder / 'SHA256SUMS').read_bytes()), 'VERIFIED_MANIFEST')
        release.verify(folder, os.environ['RELEASE_TAG'])
    else:
        raise ValueError('Unknown release verification step')
