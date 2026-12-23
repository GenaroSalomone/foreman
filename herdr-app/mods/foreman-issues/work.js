// Who works on which issue: the executors hw already tracks (the cockpit's state files) and the pull
// requests GitHub already links, joined by rules a person can read. Pure: no app import, so it runs under
// plain node (work.test.mjs). Behavior: README.md, "Chips".

// The lane whose product repo is this GitHub repo, matched on `owner/repo` EXACTLY: a same-named repo under
// another owner (a fork, a stranger's) is not the lane's. main.js fills it from the `lanes` of the file the layout's `config`
// names; a repo with no entry has no brainer to hand an issue to.
export const LANE_OF_REPO = {};
export const laneOfRepo = (nameWithOwner) =>
  typeof nameWithOwner === "string" && Object.hasOwn(LANE_OF_REPO, nameWithOwner) ? LANE_OF_REPO[nameWithOwner] : null;

// A state file older than this is not evidence of a running executor (the contract's own limit).
export const MAX_AGE = 60000;
const ATTENTION = new Set(["challenge", "ask", "blocked", "report", "working", "idle", "gone"]);

// The executors of every fresh state file, and how many files were fresh (none fresh: hw is not writing,
// so "no executor" would be a guess); a dead, stale or foreign-schema file contributes nothing.
// Only the fields this panel uses are read (cockpit/schema.json v1); a row missing one is skipped.
export function executors(texts, now) {
  const rows = [];
  let fresh = 0;
  for (const text of texts) {
    let s;
    try { s = JSON.parse(text); } catch { continue; }
    if (!s || s.schema !== 1 || !Array.isArray(s.rows) || typeof s.generated_at !== "number") continue;
    const age = now - s.generated_at;
    if (age < 0 || age > MAX_AGE || s.herdr?.ok === false) continue;
    fresh++;
    for (const r of s.rows) {
      if (r && typeof r.project === "string" && typeof r.task === "string" && ATTENTION.has(r.attention)) {
        rows.push({ id: String(r.id ?? `${r.project}:${r.task}`), project: r.project, task: r.task,
          title: typeof r.title === "string" ? r.title : "", attention: r.attention });
      }
    }
  }
  return { rows, fresh };
}

// The issue numbers a text names: `owner/repo#N`, a github issue URL, or a bare `#N` (bare ones carry repo null).
export function refsIn(text) {
  const out = [];
  const s = String(text ?? "");
  for (const m of s.matchAll(/github\.com\/([\w.-]+\/[\w.-]+)\/issues\/(\d+)/g)) out.push({ repo: m[1], number: Number(m[2]) });
  for (const m of s.matchAll(/([\w.-]+\/[\w.-]+)#(\d+)/g)) out.push({ repo: m[1], number: Number(m[2]) });
  for (const m of s.matchAll(/(?<![\w/.-])#(\d+)\b/g)) out.push({ repo: null, number: Number(m[1]) });
  return out;
}

// gh's statusCheckRollup (CheckRun: status/conclusion; StatusContext: state) as one word.
const BAD = new Set(["FAILURE", "TIMED_OUT", "CANCELLED", "STARTUP_FAILURE", "ACTION_REQUIRED", "ERROR"]);
export function checksOf(rollup) {
  if (!Array.isArray(rollup) || rollup.length === 0) return "none";
  let pending = false;
  for (const c of rollup) {
    const verdict = String(c.conclusion || c.state || "").toUpperCase();
    if (BAD.has(verdict)) return "fail";
    const done = c.status ? String(c.status).toUpperCase() === "COMPLETED" : verdict !== "PENDING" && verdict !== "EXPECTED";
    if (!done || verdict === "PENDING" || verdict === "EXPECTED" || verdict === "") pending = true;
  }
  return pending ? "pending" : "pass";
}

// A `gh pr list --json` entry as the panel's PR.
export const prOf = (repo, p) => ({
  repo, number: p.number, url: p.url, state: String(p.state).toUpperCase(), branch: p.headRefName ?? "",
  checks: checksOf(p.statusCheckRollup), closes: (p.closingIssuesReferences ?? []).map((i) => i.number),
});

// {executor, pr} per issue key `owner/repo#N`. An executor works on an issue when its pull request (branch
// `task/<task>`, the lanes' branch rule) closes it, or when its task name or brief title names the issue.
// First match wins, in hw's own order (the most urgent first). A pull request shows when it closes the issue
// or is the linked executor's branch; an open one beats a merged one; a closed-unmerged one shows nothing.
export function linkWork(issues, execs, prs) {
  const links = new Map();
  for (const issue of issues) {
    const repo = issue.repository.nameWithOwner;
    const lane = laneOfRepo(repo);
    const mine = prs.filter((p) => p.repo === repo);
    const closing = mine.filter((p) => p.closes.includes(issue.number));
    const named = (e) => refsIn(`${e.task} ${e.title}`).some((r) => r.number === issue.number && (r.repo === repo || (r.repo === null && e.project === lane)));
    const executor = execs.find((e) => e.project === lane && (named(e) || closing.some((p) => p.branch === `task/${e.task}`))) ?? null;
    const branch = executor && mine.find((p) => p.branch === `task/${executor.task}`);
    const shown = [...closing, ...(branch ? [branch] : [])].filter((p) => p.state === "OPEN" || p.state === "MERGED");
    const pr = shown.find((p) => p.state === "OPEN") ?? shown[0] ?? null;
    links.set(`${repo}#${issue.number}`, { executor, pr });
  }
  return links;
}

// The chips of one link, in the order they read: the executor, then the pull request. Nothing, for an issue
// nobody works on. `kind` is tokens.js's kind for the dot; `tone` colors a pull request's dot.
const EXEC_TEXT = { working: "working", idle: "idle", ask: "asks", report: "reported", blocked: "blocked", challenge: "challenge", gone: "gone" };
const PR_TEXT = { pass: "passing", fail: "failing", pending: "running", none: "open" };
export function chipsOf(link) {
  const chips = [];
  if (link?.executor) chips.push({ id: "exec", kind: "executor", attention: link.executor.attention, text: EXEC_TEXT[link.executor.attention] });
  const pr = link?.pr;
  if (pr) {
    const merged = pr.state === "MERGED";
    chips.push({ id: "pr", kind: "pr", tone: merged ? "merged" : pr.checks, text: `PR ${merged ? "merged" : PR_TEXT[pr.checks]}`, url: pr.url });
  }
  return chips;
}

// The Work filter: `none` is "ready to dispatch" (nobody on it, no pull request open or merged for it).
export const WORK = [{ id: "any", label: "Any work" }, { id: "none", label: "No executor" }, { id: "active", label: "In flight" }];
export function matchesWork(mode, link) {
  const executor = Boolean(link?.executor);
  const pr = Boolean(link?.pr);
  if (mode === "none") return !executor && !pr;
  if (mode === "active") return executor || pr;
  return true;
}
