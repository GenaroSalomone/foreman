// Offline real-Pi PTY regression: no prompt is sent and no inference occurs.
import assert from 'node:assert/strict';
import { spawnSync } from 'node:child_process';
import { mkdtempSync, writeFileSync, rmSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join, resolve } from 'node:path';

const dir = mkdtempSync(join(tmpdir(), 'pi-footer-'));
const extension = resolve('setup/pi/readable-footer.ts');
const pty = String.raw`
import os, pty, fcntl, termios, struct, select, time, signal, sys
pid, fd = pty.fork()
if pid == 0:
 os.execvpe('pi', sys.argv[1:], os.environ)
def size(w):
 fcntl.ioctl(fd, termios.TIOCSWINSZ, struct.pack('HHHH', 35, w, 0, 0)); os.kill(pid, signal.SIGWINCH)
initial = int(os.environ.get('FIXTURE_WIDTH', '100'))
size(initial)
out = b''
for width in ((initial,) if os.environ.get('FIXTURE_WIDTH') else (100, 25, 100)):
 size(width); end = time.monotonic() + 1.5
 while time.monotonic() < end:
  ready, _, _ = select.select([fd], [], [], 0.1)
  if ready:
   try: out += os.read(fd, 65536)
   except OSError: break
try: os.write(fd, b'\x04')
except OSError: pass
time.sleep(0.2)
try: os.kill(pid, signal.SIGKILL)
except ProcessLookupError: pass
os.waitpid(pid, 0)
sys.stdout.buffer.write(out)
`;
try {
  for (const args of [['init', '-q', '-b', 'fixture-branch-longname', dir], ['-C', dir, '-c', 'user.name=Fixture', '-c', 'user.email=fixture@example.invalid', 'commit', '-q', '--allow-empty', '-m', 'fixture']]) {
    const git = spawnSync('git', args, {encoding:'utf8'});
    assert.equal(git.status, 0, git.stderr);
  }
  const fixture = join(dir, 'fixture.ts');
  writeFileSync(fixture, `import footer from ${JSON.stringify(extension)};\nexport default function(pi) {\n  footer({on(name, fn) { pi.on(name, (event, ctx) => fn(event, new Proxy(ctx, {get(target, key) { if(key === 'getContextUsage') return () => process.env.FIXTURE_UNKNOWN ? {tokens:null,percent:null,contextWindow:400000} : {tokens:320000,percent:80,contextWindow:400000}; if(key === 'model' && process.env.FIXTURE_WIDTH) return {...target.model, id:'gpt-6.2-sol'}; return Reflect.get(target,key); }}))); }, getThinkingLevel: () => process.env.FIXTURE_WIDTH ? 'medium' : pi.getThinkingLevel()});\n  pi.on('session_start', (_e, ctx) => ctx.ui.setStatus('subagents', 'subagents: 2 running'));\n}\n`);
  function run(extra, unknown = false, width = 0) {
    const args = ['-c', pty, 'pi', '--offline', '--no-session', '-ne', '-na', '-ns', '-nc', '--no-mcp', '--model', 'openai/gpt-4o', '--api-key', 'offline', ...extra];
    const result = spawnSync('python3', args, {encoding:'utf8', timeout:20000, cwd:dir, env:{PATH:process.env.PATH, HOME:dir, PI_CODING_AGENT_DIR:join(dir,'agent'), TERM:'xterm-256color', PI_EXPERIMENTAL:'1', ...(unknown ? {FIXTURE_UNKNOWN:'1'} : {}), ...(width ? {FIXTURE_WIDTH:String(width)} : {})}});
    assert.equal(result.status, 0, result.stderr || result.error?.message);
    return result.stdout;
  }
  const old = run([]);
  const current = run(['-e', fixture]);
  const unknown = run(['-e', fixture], true);
  const strip = s => s.replace(/\x1b\[[0-?]*[ -/]*[@-~]/g, '').replace(/\x1b\][^\x07]*(?:\x07|\x1b\\)/g, '');
  assert.match(strip(old), /gpt-4o/);
  assert.match(strip(current), /320k\/400k/);
  assert.match(strip(current), /subagents: 2 running/);
  assert.match(strip(current), /thinking off/);
  assert.match(strip(old), /\bxp\b/);
  assert.match(strip(current), /320k\/400k.{0,60}\bxp\b/);
  assert.match(strip(unknown), /\?\/400k/);
  assert.match(current, /\x1b\[1m/); // bold model in the real TUI
  const narrow25 = strip(run(['-e', fixture], false, 25));
  const narrow20 = strip(run(['-e', fixture], false, 20));
  const missing = [
    [/gpt-6\.2-sol/, narrow25, '25: model'],
    [/thinking medium/, narrow25, '25: thinking'],
    [/fixture-branch-longname/, narrow25, '25: branch'],
    [/320k\/400k.{0,40}xp/, narrow20, '20: xp'],
  ].filter(([pattern, frame]) => !pattern.test(frame)).map(([, , name]) => name);
  assert.deepEqual(missing, [], `missing from independent frames: ${missing.join(', ')}`);
  console.log('old: built-in footer shows gpt-4o; new: 320k/400k, thinking off, subagents: 2 running');
  console.log('ok - offline Pi PTY, unknown context and 100→25→100 resize');
} finally { rmSync(dir, {recursive:true, force:true}); }
