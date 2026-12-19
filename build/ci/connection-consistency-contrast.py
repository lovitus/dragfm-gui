#!/usr/bin/env python3
"""One-time Issue 3 behavioral controls in an owned hosted checkout.

Withdraw only the documented fixes, keeping the new
public signatures and actual test fixtures. The permanent full positive
producer follows this step; compile/setup/timeout failures never count as red.
"""
import argparse
import hashlib
import json
import os
from pathlib import Path
import subprocess
import tempfile


def go_red(checkout, output, package, tests, expected, controls=()):
    with output.open('wb') as stream:
        result = subprocess.run(['go', 'test', '-mod=vendor', '-count=1', '-timeout=90s', '-json', package,
                                 '-run', '^(' + '|'.join(tests) + ')$'], cwd=checkout,
                                stdout=stream, stderr=subprocess.STDOUT, timeout=120)
    events = [json.loads(line) for line in output.read_text().splitlines() if line.startswith('{')]
    failures = {item['Test'] for item in events if item.get('Test') and item.get('Action') == 'fail'}
    passes = {item['Test'] for item in events if item.get('Test') and item.get('Action') == 'pass'}
    allowed = set(expected)
    for name in expected:
        parts = name.split('/')
        allowed.update('/'.join(parts[:index]) for index in range(1, len(parts)))
    if (result.returncode != 1 or not set(expected).issubset(failures) or failures - allowed
            or not set(controls).issubset(passes) or any(item.get('Action') == 'skip' for item in events)):
        raise RuntimeError(f'{package}: expected behavioral failures/control passes were not established; exit={result.returncode}; failures={sorted(failures)}; passes={sorted(passes)}')
    for name, marker in expected.items():
        lines = ''.join(item.get('Output', '') for item in events if item.get('Test') == name)
        if marker not in lines:
            raise RuntimeError(f'{name}: designated old-behavior marker is absent')
    return dict(failed=sorted(failures), positive_controls=sorted(passes), designated_markers=expected)


def draft_credentials_red(root, checkout, owned, report):
    patch = root / 'build/ci/draft-credentials-red.patch'
    subprocess.run(['git', 'apply', str(patch)], cwd=checkout,
                   check=True, capture_output=True, timeout=10)
    result_path = owned / 'draft-credentials.json'
    with (owned / 'draft-credentials.log').open('wb') as stream:
        result_process = subprocess.run(['npm', 'test', '--', '--run',
            'src/components/ConfigEditor.test.ts', 'src/components/ConfigEditorComponent.test.tsx',
            '--reporter=json', '--outputFile=' + str(result_path)], cwd=checkout / 'frontend',
            stdout=stream, stderr=subprocess.STDOUT, timeout=90)
    result = json.loads(result_path.read_text())
    suites = result['testResults']
    marker = 'DRAFT_PASSWORD_VISIBLE_WITH_REVEAL_OFF'
    assertions = [dict(suite=Path(suite['name']).name, title=item['title'], status=item['status'],
                       marker=marker if marker in '\n'.join(item.get('failureMessages', [])) else None)
                  for suite in suites for item in suite['assertionResults']]
    report['draft_credentials'] = dict(exit=result_process.returncode,
        runtime_error_suites=result.get('numRuntimeErrorTestSuites', 0),
        unhandled_errors=len(result.get('unhandledErrors') or []), assertions=assertions,
        expected_failures=dict(incomplete_ssh=11, incomplete_socks=6, literal_socks_scheme=1,
                               deleted_ssh=1, deleted_socks=1))
    controls = {
        'ConfigEditor.test.ts': {
            *('masks the whole SSH password token ' + password + ' using the final address separator'
              for password in ('p@ss', r'p\@ss', 'p@middle@tail', '"space @ secret"',
                               r'"escaped\"@secret"', "'quoted @ secret'")),
            *('masks the whole literal SOCKS password ' + password for password in ('p%40ss', 'p@ss', 'p:#@ss')),
            'keeps multi-hop password boundaries separate from keys, ports and the shell suffix',
            'does not mask quoted username punctuation or inline key-slot names',
            'masks inert legacy credentials including escaped quotes and newlines',
            'masks inline SSH/SOCKS passwords and optional password fields',
            'does not treat host ports or headings as secrets',
        },
        'ConfigEditorComponent.test.tsx': {
            'does not erase the Markdown draft when showing/hiding passwords',
            'preserves edits made while a connection policy save is in flight',
            'keeps the selected test successful when its older running snapshot arrives later',
        },
    }
    failures = [item for item in assertions if item['status'] == 'failed']
    pure_failures = [item for item in failures if item['suite'] == 'ConfigEditor.test.ts']
    component_failures = [item for item in failures if item['suite'] == 'ConfigEditorComponent.test.tsx']
    deleted_titles = {"keeps a deleted 'SSH' address from revealing the draft password",
                      "keeps a deleted 'SOCKS' address from revealing the draft password"}
    if (result_process.returncode != 1 or result.get('numRuntimeErrorTestSuites', 0)
            or result.get('unhandledErrors') or result.get('numPendingTests', 0) or result.get('numTodoTests', 0)
            or len(suites) != 2 or {Path(suite['name']).name for suite in suites} != set(controls)
            or any(not suite['assertionResults'] for suite in suites)
            or len(assertions) != 37 or len({(item['suite'], item['title']) for item in assertions}) != 37
            or any(item['status'] not in ('passed', 'failed') for item in assertions)
            or len(failures) != 20 or any(item['marker'] != marker for item in failures)
            or len(pure_failures) != 18
            or sum(item['title'].startswith('hides an incomplete SSH credential ') for item in pure_failures) != 11
            or sum(item['title'].startswith('hides an incomplete SOCKS credential ') for item in pure_failures) != 6
            or sum(item['title'] == 'keeps a literal SOCKS scheme inside the password masked' for item in pure_failures) != 1
            or len(component_failures) != 2 or {item['title'] for item in component_failures} != deleted_titles
            or any({item['title'] for item in assertions if item['suite'] == suite and item['status'] == 'passed'} != titles
                   for suite, titles in controls.items())):
        raise RuntimeError('Draft credential controls did not establish all 20 designated red assertions and 17 existing positive controls')
    subprocess.run(['git', 'apply', '--reverse', str(patch)], cwd=checkout,
                   check=True, capture_output=True, timeout=10)
    subprocess.run(['git', 'diff', '--exit-code'], cwd=checkout, check=True, capture_output=True, timeout=10)


def drag_lifecycle_red(root, checkout, owned, report, case):
    patch = root / 'build/ci' / (case + '-red.patch')
    subprocess.run(['git', 'apply', str(patch)], cwd=checkout,
                   check=True, capture_output=True, timeout=10)
    result_path = owned / 'drag-lifecycle.json'
    try:
        with (owned / 'drag-lifecycle.log').open('wb') as stream:
            process = subprocess.run(['npm', 'test', '--', '--run',
                'src/components/WorkspaceComponent.test.tsx', '--reporter=json', '--outputFile=' + str(result_path)],
                cwd=checkout / 'frontend', stdout=stream, stderr=subprocess.STDOUT, timeout=90)
    finally:
        # This suite uses only synthetic, in-memory endpoints. Preserve its
        # actual assertion diagnostics even on timeout/reader failure, before
        # the disposable checkout disappears. Never publish runner paths.
        report['diagnostics'] = []
        for name in ('drag-lifecycle.json', 'drag-lifecycle.log'):
            source = owned / name
            if not source.is_file():
                continue
            sanitized = source.read_text(errors='replace')
            for value, label in ((str(owned), '[fixture]'), (str(root), '[checkout]'),
                                 (os.environ.get('RUNNER_TEMP'), '[runner-temp]'),
                                 (os.environ.get('HOME'), '[runner-home]')):
                if value:
                    sanitized = sanitized.replace(value, label)
            destination = root / 'test-results/connection-consistency-contrast' / name.replace('.', '-sanitized.', 1)
            destination.write_text(sanitized)
            report['diagnostics'].append(dict(file=destination.name,
                sha256=hashlib.sha256(destination.read_bytes()).hexdigest()))
    result = json.loads(result_path.read_text())
    suites = result['testResults']
    assertions = [item for suite in suites for item in suite['assertionResults']]
    expected = {
        **{f'clears interrupted drag on {signal} and rejects its late release': 'DRAG_INTERRUPTION_LEFT_GHOST'
           for signal in ('escape', 'blur', 'hidden', 'released-mouse', 'lost-capture')},
        **{f'uses the release location for {location} instead of the last hover': 'DRAG_RELEASE_USED_OLD_TARGET'
           for location in ('another-directory', 'outside-workspace')},
        **{f'ignores a {outcome} preview from the previous drag': 'STALE_DRAG_PREVIEW_REAPPEARED'
           for outcome in ('resolved', 'rejected')},
        'keeps a drag bound to its initiating pointer until that pointer releases': 'DRAG_ACCEPTED_ANOTHER_POINTER',
    }
    controls = {
        'refreshes the pane after every terminal prompt even when cwd is unchanged',
        'navigates to the active pane parent with no selected row',
        'runs d and h only for the selected file in the active pane',
        'drops across panes onto the hovered directory without selecting page text',
    }
    cancellation = {f'allows cancelling a prepared drop (conflict: {conflict})': 'DROP_CONFIRM_CANCEL_UNAVAILABLE'
                    for conflict in ('false', 'true')}
    if case == 'drop-confirmation':
        controls.update(expected)
        expected = cancellation
    else:
        controls.update(cancellation)
    observed = [dict(title=item['title'], status=item['status'],
                     designated_marker=expected.get(item['title']) if expected.get(item['title'], '\x00') in '\n'.join(item.get('failureMessages', [])) else None)
                for item in assertions]
    report[case.replace('-', '_')] = dict(exit=process.returncode, assertions=observed,
        runtime_error_suites=result.get('numRuntimeErrorTestSuites', 0), unhandled_errors=len(result.get('unhandledErrors') or []))
    failures = [item for item in observed if item['status'] == 'failed']
    if (process.returncode != 1 or result.get('numRuntimeErrorTestSuites', 0) or result.get('unhandledErrors')
            or result.get('numPendingTests', 0) or result.get('numTodoTests', 0)
            or len(suites) != 1 or Path(suites[0]['name']).name != 'WorkspaceComponent.test.tsx'
            or len(observed) != len(expected) + len(controls)
            or len({item['title'] for item in observed}) != len(observed)
            or {item['title'] for item in failures} != set(expected)
            or any(item['designated_marker'] != expected[item['title']] for item in failures)
            or {item['title'] for item in observed if item['status'] == 'passed'} != controls
            or any(item['status'] not in ('passed', 'failed') for item in observed)):
        raise RuntimeError(f'{case}: did not establish {len(expected)} designated failures and {len(controls)} passing controls')
    subprocess.run(['git', 'apply', '--reverse', str(patch)], cwd=checkout,
                   check=True, capture_output=True, timeout=10)
    subprocess.run(['git', 'diff', '--exit-code'], cwd=checkout, check=True, capture_output=True, timeout=10)


def command_cancel_red(root, checkout, owned, report):
    patch = root / 'build/ci/command-cancel-red.patch'
    subprocess.run(['git', 'apply', str(patch)], cwd=checkout,
                   check=True, capture_output=True, timeout=10)
    failure = 'TestQueuedSSHCommandCancellationKeepsWorkspaceAndPendingTransfer'
    controls = ['TestQueuedCommandLiveOutputPendingFailureCancelAndRestart',
                'TestPaneCommandBindsDisplayedDirectoryAndSurvivesLaterNavigation']
    raw = owned / 'command-cancel.jsonl'
    try:
        report['command_cancel'] = go_red(checkout, raw, './internal/webgui',
            [failure, *controls], {failure: 'SSH_COMMAND_CANCEL_CLOSED_WORKSPACE'}, controls)
    finally:
        # Keep the actual wire-gated assertion, including setup failures, even
        # if the reader rejects the result. This fixture has no user host or
        # credential inputs; redact runner locations before publishing it.
        report['diagnostics'] = []
        if raw.is_file():
            sanitized = raw.read_text(errors='replace')
            for value, label in ((str(owned), '[fixture]'), (str(root), '[checkout]'),
                                 (os.environ.get('RUNNER_TEMP'), '[runner-temp]'),
                                 (os.environ.get('HOME'), '[runner-home]')):
                if value:
                    sanitized = sanitized.replace(value, label)
            destination = root / 'test-results/connection-consistency-contrast/command-cancel-sanitized.jsonl'
            destination.write_text(sanitized)
            report['diagnostics'].append(dict(file=destination.name,
                sha256=hashlib.sha256(destination.read_bytes()).hexdigest()))
    subprocess.run(['git', 'apply', '--reverse', str(patch)], cwd=checkout,
                   check=True, capture_output=True, timeout=10)
    subprocess.run(['git', 'diff', '--exit-code'], cwd=checkout, check=True, capture_output=True, timeout=10)


def bash_login_red(root, checkout, owned, report):
    patch = root / 'build/ci/bash-login-red.patch'
    subprocess.run(['git', 'apply', str(patch)], cwd=checkout,
                   check=True, capture_output=True, timeout=10)
    failure = 'TestBashPTYLoginIdentityAndStartupState'
    control = 'TestPTYRetainsInteractiveProfileState'
    expected = {f'{failure}/{transport}/{state}': 'BASH_LOGIN_STATE_MISMATCH'
                for transport in ('local', 'ssh') for state in ('unset', 'empty', 'literal')}
    controls = [f'{control}/{transport}/{shell}' for transport in ('local', 'ssh') for shell in ('bash', 'zsh')]
    raw = owned / 'bash-login.jsonl'
    try:
        report['bash_login'] = go_red(checkout, raw, './internal/endpoint',
            [failure, control], expected, controls)
    finally:
        report['diagnostics'] = []
        if raw.is_file():
            sanitized = raw.read_text(errors='replace')
            for value, label in ((str(owned), '[fixture]'), (str(root), '[checkout]'),
                                 (os.environ.get('RUNNER_TEMP'), '[runner-temp]'),
                                 (os.environ.get('HOME'), '[runner-home]')):
                if value:
                    sanitized = sanitized.replace(value, label)
            destination = root / 'test-results/connection-consistency-contrast/bash-login-sanitized.jsonl'
            destination.write_text(sanitized)
            report['diagnostics'].append(dict(file=destination.name,
                sha256=hashlib.sha256(destination.read_bytes()).hexdigest()))
    subprocess.run(['git', 'apply', '--reverse', str(patch)], cwd=checkout,
                   check=True, capture_output=True, timeout=10)
    subprocess.run(['git', 'diff', '--exit-code'], cwd=checkout, check=True, capture_output=True, timeout=10)


def transfer_cancel_red(root, checkout, owned, report):
    patch = root / 'build/ci/transfer-cancel-red.patch'
    subprocess.run(['git', 'apply', str(patch)], cwd=checkout,
                   check=True, capture_output=True, timeout=10)
    failure = 'TestQueuedSFTPTransferCancellationKeepsWorkspaceAndPending'
    control = 'TestQueuedSSHCommandCancellationKeepsWorkspaceAndPendingTransfer'
    expected = {f'{failure}/{side}': 'SFTP_CANCEL_CLOSED_WORKSPACE'
                for side in ('remote-read', 'remote-write')}
    raw = owned / 'transfer-cancel.jsonl'
    try:
        report['transfer_cancel'] = go_red(checkout, raw, './internal/webgui',
            [failure, control], expected, [control])
    finally:
        report['diagnostics'] = []
        if raw.is_file():
            sanitized = raw.read_text(errors='replace')
            for value, label in ((str(owned), '[fixture]'), (str(root), '[checkout]'),
                                 (os.environ.get('RUNNER_TEMP'), '[runner-temp]'),
                                 (os.environ.get('HOME'), '[runner-home]')):
                if value:
                    sanitized = sanitized.replace(value, label)
            destination = root / 'test-results/connection-consistency-contrast/transfer-cancel-sanitized.jsonl'
            destination.write_text(sanitized)
            report['diagnostics'].append(dict(file=destination.name,
                sha256=hashlib.sha256(destination.read_bytes()).hexdigest()))
    subprocess.run(['git', 'apply', '--reverse', str(patch)], cwd=checkout,
                   check=True, capture_output=True, timeout=10)
    subprocess.run(['git', 'diff', '--exit-code'], cwd=checkout, check=True, capture_output=True, timeout=10)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--case', choices=['draft-credentials', 'drag-lifecycle', 'command-cancel', 'bash-login', 'transfer-cancel', 'saved-password', 'local-listing', 'drop-confirmation', 'fish-pty'])
    args = parser.parse_args()
    if os.environ.get('GITHUB_ACTIONS') != 'true' or not os.environ.get('RUNNER_TEMP'):
        raise RuntimeError('Connection contrast is restricted to disposable hosted runners')
    root = Path(__file__).resolve().parents[2]
    event = subprocess.check_output(['git', 'rev-parse', 'HEAD'], cwd=root, text=True).strip()
    if event != os.environ['GITHUB_SHA']:
        raise RuntimeError('Connection contrast is not the actual workflow event')
    output = root / 'test-results/connection-consistency-contrast'
    output.mkdir(parents=True, exist_ok=False)
    report = dict(success=False, event_commit=event, candidate_sha=os.environ['CANDIDATE_SHA'],
                  workflow_run=os.environ['GITHUB_RUN_ID'], workflow_attempt=os.environ['GITHUB_RUN_ATTEMPT'],
                  scope='Scoped fix withdrawals with current behavioral tests; not an unmodified historical executable.')
    report_name = 'CONNECTION_CONSISTENCY_CONTRAST.json'
    if args.case:
        report_name = {'draft-credentials': 'DRAFT_CREDENTIALS_CONTRAST.json',
                       'drag-lifecycle': 'DRAG_LIFECYCLE_CONTRAST.json',
                       'command-cancel': 'COMMAND_CANCEL_CONTRAST.json',
                       'bash-login': 'BASH_LOGIN_CONTRAST.json',
                       'transfer-cancel': 'TRANSFER_CANCEL_CONTRAST.json',
                       'saved-password': 'SAVED_PASSWORD_CONTRAST.json',
                       'local-listing': 'LOCAL_LISTING_CONTRAST.json',
                       'drop-confirmation': 'DROP_CONFIRMATION_CONTRAST.json',
                       'fish-pty': 'FISH_PTY_CONTRAST.json'}[args.case]
        report['case'] = args.case
    try:
        if args.case:
            report['tree'] = subprocess.check_output(['git', 'rev-parse', 'HEAD^{tree}'], cwd=root, text=True).strip()
        with tempfile.TemporaryDirectory(prefix='dragfm-connection-contrast-', dir=os.environ['RUNNER_TEMP']) as fixture:
            owned = Path(fixture).resolve()
            checkout = owned / 'checkout'
            subprocess.run(['git', 'worktree', 'add', '--detach', str(checkout), event], cwd=root,
                           check=True, capture_output=True, timeout=60)
            try:
                patches = ['ssh-handshake-red.patch', 'pane-binding-red.patch', 'frontend-consistency-red.patch',
                           'cwd-ownership-red.patch', 'lock-stall-red.patch', 'challenge-response-red.patch']
                if args.case:
                    patches = [args.case + '-red.patch']
                report['rollback_patch_sha256'] = {}
                for name in patches:
                    patch = root / 'build/ci' / name
                    report['rollback_patch_sha256'][name] = hashlib.sha256(patch.read_bytes()).hexdigest()
                (checkout / 'frontend/node_modules').symlink_to(root / 'frontend/node_modules', target_is_directory=True)
                if args.case == 'draft-credentials':
                    draft_credentials_red(root, checkout, owned, report)
                    report['success'] = True
                    return
                if args.case in ('drag-lifecycle', 'drop-confirmation'):
                    drag_lifecycle_red(root, checkout, owned, report, args.case)
                    report['success'] = True
                    return
                if args.case == 'command-cancel':
                    command_cancel_red(root, checkout, owned, report)
                    report['success'] = True
                    return
                if args.case == 'bash-login':
                    bash_login_red(root, checkout, owned, report)
                    report['success'] = True
                    return
                if args.case == 'transfer-cancel':
                    transfer_cancel_red(root, checkout, owned, report)
                    report['success'] = True
                    return
                if args.case == 'saved-password':
                    patch = root / 'build/ci/saved-password-red.patch'
                    subprocess.run(['git', 'apply', '--unidiff-zero', str(patch)], cwd=checkout,
                                   check=True, capture_output=True, timeout=10)
                    fixture = 'TestSavedPasswordFallbackOnRealSSH'
                    report['ssh'] = go_red(checkout, owned / 'saved-password.jsonl', './internal/webgui',
                        [fixture, 'TestComposedSSHRouteCredentialsBelongToOriginalSession'],
                        {f'{fixture}/{name}': 'SAVED_PASSWORD_FALLBACK_MISSING'
                         for name in ('password', 'keyboard-interactive', 'peer-scp')},
                        [*(f'{fixture}/{name}' for name in ('key-first', 'identical', 'wrong-fingerprint', 'partial-success', 'server-disconnect')),
                         'TestComposedSSHRouteCredentialsBelongToOriginalSession'])
                    root_policy = 'TestRootIdentityIsBoundToActualRemoteUID'
                    report['root_policy'] = go_red(checkout, owned / 'saved-password-root.jsonl', './internal/agentroute',
                        [root_policy],
                        {root_policy + '/saved-password-mixed-into-implicit-identity': 'ROOT_IDENTITY_ACCEPTED_SAVED_PASSWORD'},
                        [root_policy + '/root-initiator', root_policy + '/password-mixed-into-implicit-identity'])
                    subprocess.run(['git', 'apply', '--unidiff-zero', '--reverse', str(patch)], cwd=checkout,
                                   check=True, capture_output=True, timeout=10)
                    subprocess.run(['git', 'diff', '--exit-code'], cwd=checkout,
                                   check=True, capture_output=True, timeout=10)
                    report['success'] = True
                    return
                if args.case == 'local-listing':
                    patch = root / 'build/ci/local-listing-red.patch'
                    subprocess.run(['git', 'apply', '--unidiff-zero', str(patch)], cwd=checkout,
                                   check=True, capture_output=True, timeout=10)
                    fixture = 'TestLocalPaneNavigationReapsSupersededListing'
                    control = 'TestLocalListAndDirectoryDropTarget'
                    report['navigation'] = go_red(checkout, owned / 'local-listing.jsonl', './internal/webgui',
                        [fixture, control], {fixture: 'LOCAL_LIST_SUPERSEDED_STILL_RUNNING'}, [control])
                    subprocess.run(['git', 'apply', '--unidiff-zero', '--reverse', str(patch)], cwd=checkout,
                                   check=True, capture_output=True, timeout=10)
                    subprocess.run(['git', 'diff', '--exit-code'], cwd=checkout,
                                   check=True, capture_output=True, timeout=10)
                    report['success'] = True
                    return
                if args.case == 'fish-pty':
                    patch = root / 'build/ci/fish-pty-red.patch'
                    subprocess.run(['git', 'apply', '--unidiff-zero', str(patch)], cwd=checkout,
                                   check=True, capture_output=True, timeout=10)
                    fixture = 'TestSSHPTYWithFishLoginAccount'
                    control = 'TestPTYRetainsInteractiveProfileState'
                    report['fish_pty'] = go_red(checkout, owned / 'fish-pty.jsonl', './internal/endpoint',
                        [fixture, control], {
                            fixture + '/default-fish': 'SSH_LOGIN_SHELL_MISMATCH',
                            fixture + '/configured-bash': 'SSH_FISH_PARSED_POSIX_BOOTSTRAP',
                        }, [control])
                    subprocess.run(['git', 'apply', '--unidiff-zero', '--reverse', str(patch)], cwd=checkout,
                                   check=True, capture_output=True, timeout=10)
                    subprocess.run(['git', 'restore', '--source=HEAD', '--', 'internal/endpoint/ssh.go'],
                                   cwd=checkout, check=True, capture_output=True, timeout=10)
                    subprocess.run(['git', 'diff', '--exit-code'], cwd=checkout,
                                   check=True, capture_output=True, timeout=10)
                    report['success'] = True
                    return
                # Keep controls separate: an old terminal filter must not hide
                # a workspace gate failure, and an old connector must not
                # substitute a handshake hang for the Lock cleanup defect.
                subprocess.run(['git', 'apply', str(root / 'build/ci/frontend-consistency-red.patch')], cwd=checkout,
                               check=True, capture_output=True, timeout=10)
                frontend_report = owned / 'frontend.json'
                with (owned / 'frontend.log').open('wb') as stream:
                    frontend = subprocess.run(['npm', 'test', '--', '--run',
                        'src/components/TerminalPaneEvents.test.tsx', 'src/components/ConfigEditor.test.ts',
                        'src/AppChallengeEvents.test.tsx',
                        '-t', 'Markdown credential masking|reconciles|ignores|shows a refused|dismisses only',
                        '--reporter=json', '--outputFile=' + str(frontend_report)],
                        cwd=checkout / 'frontend', stdout=stream, stderr=subprocess.STDOUT, timeout=90)
                result = json.loads(frontend_report.read_text())
                assertions = [item for suite in result['testResults'] for item in suite['assertionResults']]
                failures = [item for item in assertions if item['status'] == 'failed']
                allowed = ('reconciles an unchanged fresh prompt', 'ignores an old refused navigation',
                    'reconciles a resumed prompt', 'masks the whole SSH password token',
                    'keeps multi-hop password boundaries', 'does not mask quoted username punctuation',
                    'dismisses only the cancelled connection challenge')
                required = ('reconciles an unchanged fresh prompt', 'ignores an old refused navigation',
                    'reconciles a resumed prompt', 'masks the whole SSH password token p@ss',
                    'keeps multi-hop password boundaries', 'dismisses only the cancelled connection challenge')
                if (frontend.returncode != 1 or result.get('numRuntimeErrorTestSuites', 0) or not failures
                        or any(not any(label in item['fullName'] for label in allowed) for item in failures)
                        or any(not any(label in item['fullName'] for item in failures) for label in required)
                        or any(not suite['assertionResults'] for suite in result['testResults'])):
                    raise RuntimeError('Frontend controls did not establish the designated behavior failures: ' +
                        json.dumps(dict(exit=frontend.returncode, failed=[item['fullName'] for item in failures])))
                markers = {
                    'reconciles an unchanged fresh prompt': 'FRESH_PROMPT_RESTORES_CWD',
                    'ignores an old refused navigation': 'OBSOLETE_REFUSAL_CLEARED_NAVIGATION',
                    'reconciles a resumed prompt': 'EARLY_PROMPT_RESTORES_CWD',
                    'masks the whole SSH password token': 'SSH_PASSWORD_MASK_BOUNDARY',
                    'keeps multi-hop password boundaries': 'SSH_PASSWORD_MASK_BOUNDARY',
                    'does not mask quoted username punctuation': 'SSH_PASSWORD_MASK_BOUNDARY',
                    'dismisses only the cancelled connection challenge': 'cancelled challenge remains actionable',
                }
                for item in failures:
                    marker = next(value for prefix, value in markers.items() if prefix in item['fullName'])
                    if marker not in '\n'.join(item.get('failureMessages', [])):
                        raise RuntimeError('Frontend failed before its designated assertion: ' + item['fullName'])
                report['frontend'] = dict(failed=[item['fullName'] for item in failures],
                    positive_controls=[item['fullName'] for item in assertions if item['status'] == 'passed'])
                subprocess.run(['git', 'apply', '--reverse', str(root / 'build/ci/frontend-consistency-red.patch')], cwd=checkout,
                               check=True, capture_output=True, timeout=10)

                subprocess.run(['git', 'apply', str(root / 'build/ci/challenge-response-red.patch')], cwd=checkout,
                               check=True, capture_output=True, timeout=10)
                late_report = owned / 'challenge-response.json'
                with (owned / 'challenge-response.log').open('wb') as stream:
                    late = subprocess.run(['npm', 'test', '--', '--run', 'src/AppChallengeEvents.test.tsx',
                        '-t', '^does not attach a late cancelled challenge error',
                        '--reporter=json', '--outputFile=' + str(late_report)], cwd=checkout / 'frontend',
                        stdout=stream, stderr=subprocess.STDOUT, timeout=90)
                result = json.loads(late_report.read_text())
                assertions = [item for suite in result['testResults'] for item in suite['assertionResults']]
                failures = [item for item in assertions if item['status'] == 'failed']
                report['challenge_response'] = dict(exit=late.returncode,
                    runtime_error_suites=result.get('numRuntimeErrorTestSuites', 0),
                    assertions=[dict(title=item['title'], status=item['status']) for item in assertions],
                    designated_marker_observed=any('obsolete challenge error contaminated the current prompt' in '\n'.join(item.get('failureMessages', [])) for item in failures))
                if (late.returncode != 1 or result.get('numRuntimeErrorTestSuites', 0) or len(failures) != 1
                        or failures[0]['title'] != 'does not attach a late cancelled challenge error to a different active confirmation'
                        or 'obsolete challenge error contaminated the current prompt' not in '\n'.join(failures[0].get('failureMessages', []))):
                    raise RuntimeError('Late challenge response did not fail after the next prompt became active')
                report['challenge_response'].update(failed=failures[0]['fullName'], marker='obsolete challenge error contaminated the current prompt')
                subprocess.run(['git', 'apply', '--reverse', str(root / 'build/ci/challenge-response-red.patch')], cwd=checkout,
                               check=True, capture_output=True, timeout=10)

                subprocess.run(['git', 'apply', str(root / 'build/ci/cwd-ownership-red.patch')], cwd=checkout,
                               check=True, capture_output=True, timeout=10)
                workspace_report = owned / 'workspace.json'
                with (owned / 'workspace.log').open('wb') as stream:
                    workspace = subprocess.run(['npm', 'test', '--', '--run', 'src/components/WorkspaceTerminalRace.test.tsx',
                        '--reporter=json', '--outputFile=' + str(workspace_report)], cwd=checkout / 'frontend',
                        stdout=stream, stderr=subprocess.STDOUT, timeout=90)
                result = json.loads(workspace_report.read_text())
                assertions = [item for suite in result['testResults'] for item in suite['assertionResults']]
                failures = [item for item in assertions if item['status'] == 'failed']
                required = {
                    'restores the original connection latest cwd after a failed endpoint switch': 'SWITCH_FAILURE_CWD_RECOVERY',
                    **{f'keeps newer user navigation to {path} when the resumed prompt is {order} an old cd refusal': 'NEWER_LIST_OWNS_CWD_GATE'
                       for path in ('/one', '/two') for order in ('before', 'after')},
                }
                if (workspace.returncode != 1 or result.get('numRuntimeErrorTestSuites', 0)
                        or {item['title'] for item in failures} != set(required)
                        or any(required[item['title']] not in '\n'.join(item.get('failureMessages', [])) for item in failures)
                        or len([item for item in assertions if item['status'] == 'passed']) != 3):
                    raise RuntimeError('Workspace controls did not establish both designated races and three positive controls: ' +
                        json.dumps(dict(exit=workspace.returncode, failed=[item['fullName'] for item in failures])))
                report['workspace'] = dict(failed=[item['fullName'] for item in failures], designated_markers=required,
                    positive_controls=[item['fullName'] for item in assertions if item['status'] == 'passed'])
                subprocess.run(['git', 'apply', '--reverse', str(root / 'build/ci/cwd-ownership-red.patch')], cwd=checkout,
                               check=True, capture_output=True, timeout=10)

                handshake = 'TestSSHHandshakeBudgetAndCancellation'
                lifetime = 'TestSSHHandshakeConfirmationAndSessionLifetime'
                expected = {f'{handshake}/{stage}/{route}/{stop}': 'handshake-budget-ignored: observed SSH handshake did not stop'
                    for stage in ('banner', 'key-exchange') for route in ('direct', 'jump', 'fork') for stop in ('timeout', 'cancel')}
                expected[lifetime + '/cancel-prompt'] = 'cancelled host-key prompt lost cancellation'
                subprocess.run(['git', 'apply', str(root / 'build/ci/ssh-handshake-red.patch')], cwd=checkout,
                               check=True, capture_output=True, timeout=10)
                report['handshake'] = go_red(checkout, owned / 'handshake.jsonl', './internal/endpoint', [handshake, lifetime], expected,
                    [lifetime + '/' + name for name in ('pinned', 'accept-after-budget', 'rekey-after-dial')])
                subprocess.run(['git', 'apply', '--reverse', str(root / 'build/ci/ssh-handshake-red.patch')], cwd=checkout,
                               check=True, capture_output=True, timeout=10)

                navigation = 'TestPaneNavigationRejectsLateConnectionAndList'
                failure = 'TestPaneNavigationFailurePreservesDisplayedBindingAndRevision'
                tofu = 'TestPaneConnectionCancellationDismissesTOFU'
                identity = 'TestPaneRouteConfirmationPinsIdentityAfterDialContextEnds'
                action = 'TestPaneActionsRejectZeroAndSameNameReconnectedIdentity'
                command = 'TestPaneCommandBindsDisplayedDirectoryAndSurvivesLaterNavigation'
                expected = {
                    navigation + '/private-connect': 'late navigation returned a publishable listing after a newer selection',
                    navigation + '/shared-list': 'late navigation returned a publishable listing after a newer selection',
                    failure: 'failed directory listing silently changed the backend action target',
                    tofu: 'cancelled-pane-TOFU-still-waiting',
                    identity + '/structured': 'approved-session-key-forgotten',
                    command: 'queued command followed the late prompt or subsequent directory instead of the displayed absolute directory',
                }
                expected.update({f'{action}/{kind}/{operation}': 'displayed-connection mismatch was not rejected at admission'
                    for kind in ('zero', 'reconnected') for operation in
                    ('delete', 'hash', 'command', 'terminal', 'preview-source', 'preview-target', 'transfer-source', 'transfer-target')})
                subprocess.run(['git', 'apply', str(root / 'build/ci/pane-binding-red.patch')], cwd=checkout,
                               check=True, capture_output=True, timeout=10)
                report['pane_binding'] = go_red(checkout, owned / 'pane.jsonl', './internal/webgui',
                    [navigation, failure, tofu, identity, action, command], expected, [identity + '/route-spec'])
                subprocess.run(['git', 'apply', '--reverse', str(root / 'build/ci/pane-binding-red.patch')], cwd=checkout,
                               check=True, capture_output=True, timeout=10)
                subprocess.run(['git', 'apply', str(root / 'build/ci/lock-stall-red.patch')], cwd=checkout,
                               check=True, capture_output=True, timeout=10)
                lock = 'TestLockCompletesWithStalledRemotePTYCleanup'
                report['lock'] = go_red(checkout, owned / 'lock.jsonl', './internal/webgui', [lock],
                    {lock: 'lock-pty-cleanup-budget-ignored: observed remote PTY cleanup prevented Lock from completing'})
                subprocess.run(['git', 'apply', '--reverse', str(root / 'build/ci/lock-stall-red.patch')], cwd=checkout,
                               check=True, capture_output=True, timeout=10)
                subprocess.run(['git', 'diff', '--exit-code'], cwd=checkout, check=True, capture_output=True, timeout=10)
                report['success'] = True
            finally:
                if checkout.parent != owned or not (checkout / '.git').is_file():
                    raise RuntimeError('Connection contrast worktree ownership is ambiguous')
                subprocess.run(['git', 'worktree', 'remove', '--force', str(checkout)], cwd=root,
                               check=True, capture_output=True, timeout=60)
    except Exception as error:
        report['success'] = False
        report['failure'] = str(error).replace(str(root), '[checkout]')
        raise
    finally:
        (output / report_name).write_text(json.dumps(report, indent=2) + '\n')


if __name__ == '__main__':
    main()
