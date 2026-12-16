import importlib.machinery
import importlib.util
import json
import os
import time
from pathlib import Path
import sys
import tempfile
import unittest
from unittest.mock import patch

ROOT = Path(__file__).resolve().parents[3]
loader = importlib.machinery.SourceFileLoader('codex_usage', str(ROOT / 'bin/codex-usage-tee'))
spec = importlib.util.spec_from_loader(loader.name, loader)
usage = importlib.util.module_from_spec(spec)
loader.exec_module(usage)

SERVER = r'''
import json, sys, time
mode = sys.argv[1]
for line in sys.stdin:
    msg = json.loads(line)
    method = msg['method']
    if method == 'initialized': continue
    if mode == 'timeout': time.sleep(2); break
    if method == 'initialize': result = {}
    elif method == 'account/read': result = {'account': {'type': 'apiKey' if mode == 'unauth' else 'chatgpt'}}
    elif method == 'account/rateLimits/read': result = {'rateLimits': {'primary': {'windowDurationMins': 10080, 'usedPercent': 32}, 'secondary': {'windowDurationMins': 300, 'usedPercent': 0}}}
    else: raise Exception('unexpected method')
    print(json.dumps({'id': msg['id'], 'result': result}), flush=True)
'''

class CodexUsageTests(unittest.TestCase):
    def test_windows_by_duration_and_zero(self):
        five = {'windowDurationMins': 300, 'usedPercent': 0}
        seven = {'windowDurationMins': 10080, 'usedPercent': 42}
        self.assertEqual(usage.windows({'primary': seven, 'secondary': five}), {'five_hour': {'used_percentage': 0}, 'seven_day': {'used_percentage': 42}})
        self.assertEqual(usage.windows({'primary': seven}), {'seven_day': {'used_percentage': 42}})
        self.assertEqual(usage.windows({'primary': {'windowDurationMins': 300}}), {})
        self.assertEqual(len(usage.windows({'primary': five, 'secondary': five})), 1)

    def test_rpc_and_unauthenticated_and_timeout(self):
        with tempfile.TemporaryDirectory() as d:
            server = Path(d) / 'server.py'
            server.write_text(SERVER)
            cmd = lambda mode: (sys.executable, str(server), mode)
            self.assertEqual(usage.query(cmd('ok')), {'five_hour': {'used_percentage': 0}, 'seven_day': {'used_percentage': 32}})
            self.assertIsNone(usage.query(cmd('unauth')))
            with self.assertRaises(TimeoutError): usage.query(cmd('timeout'), timeout=.1)

    def test_failed_refresh_preserves_stale_and_throttles(self):
        with tempfile.TemporaryDirectory() as d, patch.dict(os.environ, {'HW_USAGE_DIR': d}), patch.object(usage, 'query', return_value=None) as q:
            old = Path(d) / 'chatgpt.json'
            old.write_text(json.dumps({'written_at': int(time.time()), 'rate_limits': {'seven_day': {'used_percentage': 42}}}))
            usage.main()
            usage.main()
            data = json.loads(old.read_text())
            self.assertGreaterEqual(time.time() - data['written_at'], 901)
            self.assertEqual(data['rate_limits']['seven_day']['used_percentage'], 42)
            self.assertEqual(q.call_count, 1)

if __name__ == '__main__': unittest.main()
