# Agent instructions

Rules for AI agents and other tools that edit this repository.
Humans can follow the same rules.

## Design

### Delete, then simplify

Apply these **in order**:

1. **Delete the part or process** — Prefer removing code, steps, options, and workflows over keeping them “just in case.” If we never have to put something back, we probably aren’t deleting enough.
2. **Simplify or optimize** — Only after deletion. Do not polish or speed up something that should not exist.

### Design rules

- Prefer the simplest design that works. No abstractions, helpers, options, or layers “for later.”
- Only implement what was explicitly requested. Do not add extras (telemetry, configurability, polish, alternate code paths, speculative error handling).
- If something extra seems necessary, **ask and get confirmation before adding it** to the codebase.
- Prefer deleting or not writing code over clever generality.
- **Minimize entropy** — Prefer the existing pattern over a new one. Don’t introduce a second way to do the same thing, scatter one-off conventions, or leave dead/parallel paths. A change should leave the tree more uniform, not more varied.
- **Single source of truth** — One script, one doc, or one config for one job. Do not keep two near-copies (for example two Proton launch wrappers). Share or delete until one remains. Keep the same file name when you copy into a pack.

## Workflow

### Branches

For an issue ticket, create a branch named `dev/{ticket-number}-{short-branch-description}`.

Example: `dev/127-role-queue-wait-estimates`.

### When to use git

NEVER commit, push, amend, create PRs, or update PRs unless the user explicitly asks for that action in the **current message** (e.g. “commit”, “push”, “open a PR”, “submit PR”).

- Local code changes are fine when asked to implement something.
- Leave changes **uncommitted by default**.
- Do not instruct subagents to commit, push, or open/update PRs unless the user asked.

### Commit messages and PR titles

When the user *does* ask to commit or open a PR, use [Conventional Commits](https://www.conventionalcommits.org/) for **all git commit messages** and **all PR titles**.

```
<type>(<optional-scope>): <subject>
```

- **Subject**: imperative mood, lowercase after the type prefix, no trailing period
- **Scope**: optional; short noun for the area touched (e.g. `lobby`, `matchmaker`, `launcher`)
- **PR titles**: same format as the primary commit intent for that PR

| Type | Use for |
|------|---------|
| `feat` | New feature |
| `fix` | Bug fix |
| `docs` | Documentation only |
| `style` | Formatting; no logic change |
| `refactor` | Code change that is not feat/fix |
| `perf` | Performance improvement |
| `test` | Adding or updating tests |
| `build` | Build system or dependencies |
| `ci` | CI configuration |
| `chore` | Maintenance that fits nowhere else |
| `revert` | Reverts a previous commit |

```
✅ feat(lobby): estimate role queue waits from matchmaker
✅ fix(matchmaker): refresh wait times on queue change
✅ docs: merge agent instructions
✅ refactor: remove fixed waitSeconds stubs

❌ Added role queue wait estimates.
❌ Fix: Refresh wait times.
❌ feat(lobby): Add role queue wait estimates.
```

## Writing

Write project docs (Markdown, READMEs, issues, pull requests) and code comments in the style of
[ASD-STE100](https://www.asd-ste100.org/) Simplified Technical English: short, clear, one idea per sentence.

### Comments

- Comments are rare and short: explain non-obvious *why*, never restate the code.
- No narrating comments, banners, or essay-length docs in source.
- Do not add doc comments unless the project already uses them for that symbol kind; keep those to one line when possible.

### Do

- Use short sentences. Prefer subject–verb–object.
- Use plain words: *make*, *use*, *show*, *set*, *send*, *start*, *stop*, *keep*, *get*.
- Use one word for one meaning. Keep terms stable (same name for the same thing).
- Use active voice. Name the actor when it helps.
- Prefer present tense for facts; imperative for instructions.
- Prefer fewer lines. Cut filler (*basically*, *simply*, *in order to*, *please note*).

### Do not

- Do not use long noun stacks, jargon stacks, or vague words (*appropriate*, *various*, *etc.* without need).
- Do not use slang, idioms, or jokes in docs or comments.
- Do not write essays in comments. Put long design notes in `docs/` only when needed, still terse.
- Do not duplicate what types, names, or nearby code already say.

### Examples

```go
// BAD: This function is responsible for essentially constructing the wait-time
// payload that ultimately gets shipped to the client so that it can display ETAs.
func WaitTimes(waits []RoleWait) Message

// GOOD: WaitTimes builds the estimated waits for the role cards.
func WaitTimes(waits []RoleWait) Message
```

```markdown
<!-- BAD -->
In order to better facilitate understanding of how queue estimates currently work,
it is important to note that they are basically hardcoded placeholders.

<!-- GOOD -->
Queue wait estimates come from how many players already search each role.
```

### Scope

Match this style for new and changed docs and comments.
Do not rewrite existing text unless the change needs it.
