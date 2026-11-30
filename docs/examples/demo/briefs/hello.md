---
kind: build
simplest: as ordered
requires: repo
---

# hello

## Goal

Add a file `HELLO.md` at the root of the repository with one line: what this
repository is, in your own words, after reading its README.

## Limits

- Nothing else in the repository changes.

## Verification

```
test -s HELLO.md
```

Commit it on your branch, then report with `done-invoker`, naming the commit.
