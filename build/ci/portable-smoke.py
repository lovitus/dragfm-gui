#!/usr/bin/env python3
"""Run the exact production executable on its native hosted platform.

Local filesystem acceptance is independent of the full macOS SSH suite and the
Linux remote-transport matrix. Each evidence directory records its binary hash.
"""
from __future__ import annotations
import hashlib
import json
import os
from pathlib import Path
import shutil
import subprocess
import sys
import tempfile
import threading

from portable_input import PortableInput


def digest(path: Path) -> str:
    with path.open('rb') as file:
        return hashlib.file_digest(file, 'sha256').hexdigest()


def main() -> None:
    if os.environ.get('GITHUB_ACTIONS') != 'true' or not os.environ.get('RUNNER_TEMP'):
        raise RuntimeError('Only disposable GitHub-hosted runner fixtures are supported')
    binary = Path(sys.argv[1]).resolve(strict=True)
    project = Path(__file__).resolve().parents[2]
    evidence = project / 'platform-output' / 'evidence'
    evidence.mkdir(parents=True, exist_ok=True)
    (evidence / 'BINARY_SHA256.txt').write_text(digest(binary) + '  ' + binary.name + '\n')
    root = Path(tempfile.mkdtemp(prefix='.dragfm-native-', dir=os.environ['RUNNER_TEMP'])).resolve()
    os.chmod(root, 0o700)
    if os.name == 'nt':
        user = subprocess.check_output(['whoami'], text=True).strip()
        subprocess.run(['icacls', str(root), '/inheritance:r', '/grant:r', user + ':(OI)(CI)F'], check=True, timeout=15)
    child = None
    native_input = PortableInput(evidence)
    try:
        native_input.prepare_display()
        (root / 'SMOKE_ONLY').write_bytes(b'dragfm-native-smoke-v1\n')
        source, target = root / 'source', root / 'target'
        source.mkdir(); target.mkdir(); (target / 'archive').mkdir()
        space = source / "space [brackets] it's $literal"
        space.mkdir()
        (source / 'source.txt').write_bytes(os.urandom(128*1024))
        (source / 'hash.txt').write_bytes(b'Platform hash fixture\n')
        (source / 'delete.txt').write_bytes(b'Confirmed delete fixture\n')
        expected = digest(source / 'source.txt')
        password = os.urandom(24).hex()
        script = (project / 'build/ci/portable-smoke.js').read_text(encoding='utf-8')
        history = []
        for phase in ('exercise', 'restore'):
            plan = dict(phase=phase, platform='windows' if os.name == 'nt' else sys.platform,
                        password=password, source=str(source), target=str(target),
                        spacePath=str(space), hash=digest(source / 'hash.txt'), historyIDs=history)
            (root / 'smoke.js').write_text('window.__dragfmSmokePlan=' + json.dumps(plan) + ';\n' + script, encoding='utf-8', newline='\n')
            report = root / 'report.json'
            report.unlink(missing_ok=True)
            report_seen = threading.Event()
            process_exited = threading.Event()
            bridge_failed = threading.Event()
            done = threading.Event()
            reader_done = threading.Event()
            input_errors: list[str] = []
            log_buffer = bytearray()
            log_truncated = False
            log_limit = 1 << 20
            with (evidence / (phase + '.log')).open('wb') as log:
                child = subprocess.Popen([str(binary), '--native-smoke-dir', str(root)], stdin=subprocess.PIPE, stdout=subprocess.PIPE, stderr=subprocess.STDOUT)
                def append_log(raw: bytes) -> None:
                    nonlocal log_truncated
                    log_buffer.extend(raw)
                    if len(log_buffer) > log_limit:
                        del log_buffer[:-log_limit]
                        log_truncated = True

                def watch_process() -> None:
                    child.wait()
                    process_exited.set()
                    if not report_seen.is_set():
                        done.set()

                def read_application() -> None:
                    try:
                        for raw in child.stdout:
                            line = raw.decode('utf-8', errors='replace').rstrip('\n')
                            if line.startswith('DRAGFM_NATIVE_INPUT '):
                                request = None
                                try:
                                    request = json.loads(line[len('DRAGFM_NATIVE_INPUT '):])
                                    if not isinstance(request, dict):
                                        raise ValueError('native input request must be a JSON object')
                                    response = {'id': request.get('id')}
                                    native_input.perform(child, request)
                                except Exception as error:
                                    input_errors.append(str(error))
                                    response = {'id': request.get('id') if isinstance(request, dict) else None, 'error': str(error)}
                                    try:
                                        native_input.close()
                                    except Exception as cleanup_error:
                                        input_errors.append('owned release: ' + str(cleanup_error))
                                child.stdin.write((json.dumps(response) + '\n').encode('utf-8'))
                                child.stdin.flush()
                            elif line.strip() == 'DRAGFM_NATIVE_REPORT':
                                report_seen.set()
                                done.set()
                            else:
                                append_log(raw)
                    except Exception as error:
                        input_errors.append(str(error))
                        bridge_failed.set()
                        done.set()
                    finally:
                        reader_done.set()
                        if process_exited.is_set() and not report_seen.is_set():
                            done.set()

                watcher = threading.Thread(target=watch_process, daemon=True)
                reader = threading.Thread(target=read_application, daemon=True)
                watcher.start()
                reader.start()
                phase_error: str | None = None
                if not done.wait(260):
                    input_errors.append('native platform acceptance timed out')
                    phase_error = 'Native platform acceptance timed out'
                elif report_seen.is_set():
                    try:
                        child.wait(timeout=15)
                    except subprocess.TimeoutExpired:
                        input_errors.append('native platform acceptance did not exit after its report')
                        phase_error = 'Native platform acceptance did not exit after its report'
                elif bridge_failed.is_set():
                    phase_error = 'Native platform OS input bridge failed'
                else:
                    phase_error = f'Native executable exited {child.returncode} without a report'
                if child.poll() is None:
                    child.terminate()
                    try: child.wait(timeout=10)
                    except subprocess.TimeoutExpired: child.kill(); child.wait(timeout=10)
                if child.stdin is not None:
                    child.stdin.close()
                reader.join(timeout=5)
                watcher.join(timeout=5)
                if not reader_done.is_set():
                    input_errors.append('portable smoke reader did not stop after child cleanup')
                    phase_error = phase_error or 'Native platform input bridge cleanup failed'
                native_input.close()
                if log_truncated:
                    log_buffer.extend(b'\n[portable smoke log truncated to the last 1 MiB]\n')
                log.write(bytes(log_buffer))
                if report.exists():
                    shutil.copyfile(report, evidence / (phase + '.json'))
                (evidence / (phase + '-bridge.json')).write_text(json.dumps({
                    'phase': phase,
                    'returncode': child.returncode,
                    'reportSeen': report_seen.is_set(),
                    'processExited': process_exited.is_set(),
                    'readerDone': reader_done.is_set(),
                    'bridgeFailed': bridge_failed.is_set(),
                    'inputErrors': input_errors,
                }, ensure_ascii=True, indent=2) + '\n')
                if input_errors:
                    (evidence / (phase + '-input-errors.json')).write_text(json.dumps(input_errors) + '\n')
                    phase_error = phase_error or 'Native platform OS input bridge failed'
                if phase_error:
                    raise RuntimeError(phase_error)
            if not report.exists():
                raise RuntimeError(f'Native executable exited {child.returncode} without a report; inspect {phase}.log')
            result = json.loads(report.read_text(encoding='utf-8'))
            print(json.dumps(result, ensure_ascii=True, indent=2), flush=True)
            if child.returncode != 0 or result.get('success') is not True:
                raise RuntimeError('Native platform acceptance failed')
            if phase == 'exercise':
                history = result['historyIDs']
                assert len(history) >= 5
                assert digest(target / 'archive' / 'source.txt') == expected
                assert not (source / 'source.txt').exists()
                assert not (source / 'delete.txt').exists()
                assert password.encode() not in (root / 'vault.json').read_bytes()
        (evidence / 'FILESYSTEM_VERIFIED.json').write_text(json.dumps(dict(success=True, checks=['copied/moved destination hash', 'move source removed', 'confirmed deletion', 'vault excludes plaintext master password'])) + '\n')
    finally:
        try:
            native_input.close()
        finally:
            try:
                if child is not None and child.poll() is None:
                    if child.stdin is not None:
                        child.stdin.close()
                    child.kill(); child.wait(timeout=10)
            finally:
                try:
                    native_input.restore_display()
                finally:
                    try:
                        actions_payload = {
                            'actions': native_input.counts,
                            'screen': native_input.screen_size,
                        }
                        if getattr(native_input, 'last_windows_geometry', None):
                            actions_payload['windowsGeometry'] = native_input.last_windows_geometry
                        (evidence / 'OS_INPUT_ACTIONS.json').write_text(json.dumps(actions_payload, ensure_ascii=True, indent=2) + '\n')
                    finally:
                        shutil.rmtree(root)


if __name__ == '__main__':
    main()
