// The two rules of the Issues panel, as data: which org is Work, which repos never show.
// Everything not excluded and not in the work org is Personal.
// Whose org is Work and which repos never show are one brain's own facts: main.js reads them from the file the layout's `config`
// names (herdr-app/issues.json, never exported). Without it, everything is Personal.
export const OWN = { workOrg: null, excluded: [] };
export const GROUPS = [{ id: "work", label: "Work" }, { id: "personal", label: "Personal" }];

const repoOf = (issue) => issue.repository.nameWithOwner;
export const groupOf = (issue) => (repoOf(issue).split("/")[0] === OWN.workOrg ? "work" : "personal");

// {work: [...], personal: [...]}, excluded repos dropped, order kept.
export function split(issues) {
  const out = { work: [], personal: [] };
  for (const i of issues) if (!OWN.excluded.includes(repoOf(i))) out[groupOf(i)].push(i);
  return out;
}
