// A model id as a person reads it. The same file sits in foreman-agents and foreman-cockpit (a mod cannot import outside its folder);
// foreman-cockpit/facts.test.mjs holds the copy.

// Accept IDs, not display names, aliases inferred from config, or arbitrary label text.
export const valid = (id) => typeof id === "string" && id.length <= 64 &&
  !/[^\w.@:/[\]-]/.test(id) && id.split("/").every(Boolean);

const readable = new Map([
  ["gpt-6.2-sol", "GPT-6.2 Sol"], ["gpt-6.3-astra", "GPT-6.3 Astra"],
]);

export function modelLabel(id) {
  if (!valid(id)) return null;
  const leaf = id.split("/").pop();
  const claude = /^claude-([a-z]+)-(\d{1,2})-(\d{1,2})(?:\[1m\])?$/.exec(leaf);
  if (claude) return `${claude[1][0].toUpperCase()}${claude[1].slice(1)} ${claude[2]}.${claude[3]}`;
  if (/^(fable|haiku|opus|sonnet)$/.test(leaf)) return `${leaf[0].toUpperCase()}${leaf.slice(1)}`; // the alias a subagent was started with
  return readable.get(leaf) ?? (leaf.replace(/^claude-/, "") || leaf);
}
