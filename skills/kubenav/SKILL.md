---
name: kubenav
description: Operate KubeNav (kubenav) to manage Kubernetes kubeconfigs from a terminal. Use when the user wants to switch cluster/context, change namespace, import or migrate kubeconfigs, probe whether an API server is reachable, archive or restore the whole library, or troubleshoot why a context switch did not take effect. Also use for kubenav TUI, zsh session switches (kubenav -e), and questions about kubenav's managed library, digests, or machine-readable outputs.
---

# KubeNav

KubeNav is a standalone Go CLI/TUI that owns a library of kubeconfig entries.
Every entry has a stable 32-hex ID, a display name, optional group/tags/
description, and a digest of its managed YAML. The library lives in
`~/.config/kswitch` (XDG-aware), overridable with `KUBENAV_HOME`, falling back
to legacy `KSWITCH_HOME`. The root must be a real directory, not a symlink, with
mode `0700`; KubeNav creates a missing root with `0700` when its parent exists.
If you create an isolated root yourself, use `mkdir -m 700`, and do not let
`mkdir -p` create it under the default umask.

Two distinct switch scopes matter for almost every task:

- `kubenav` / `kubenav use NAME` changes the **global default** by atomically
  repointing `~/.kube/config`.
- `kubenav -e NAME` (or `use --env`) prints a verified path for the **current
  zsh session**; the plugin exports `KUBECONFIG`. It never touches the global
  default.

`KUBECONFIG` wins over the global symlink. So a shell that previously ran
`kubenav -e` keeps its own config until `unset KUBECONFIG`.

## Core commands

```sh
kubenav                      # name-first interactive switcher
kubenav use NAME             # switch global default; ambiguity opens picker
kubenav use ID               # exact entry by stable ID (script-safe)
kubenav -e NAME              # switch only this shell (requires the zsh plugin)
kubenav current              # effective context, server, user, namespace, sources
kubenav ls [--group G] [QUERY]
kubenav show NAME|ID
kubenav edit NAME|ID         # name/group/tags/description only
kubenav ns [NAMESPACE]       # change namespace of the effective managed entry
kubenav probe [NAME|ID|--all] [--timeout 5s]
kubenav import [--legacy|--ssh HOST|--refresh] FILE
kubenav backup FILE          # refuses to overwrite
kubenav restore --to DIR FILE
kubenav rm NAME|ID           # refuses the global default
kubenav tui                  # full-screen manager
```

Exit codes: `0` success, `1` error, `2` explicit cancel (picker `Esc`,
declined confirmation, ambiguous menu quit). Scripts should branch on these
instead of matching prose.

## Known limitations

- There is no per-command help. `kubenav help ns` prints the same global help as
  `kubenav help`, and `kubenav ns --help` is taken as the namespace argument and
  fails validation. Read the flags for `import`, `probe`, `ls`, and the other
  flag-taking commands from the global help output.

## Machine-readable outputs

These are the supported contracts; human tables are display-only and may change
styling, so never parse `ls`, `show`, or `probe` output in scripts.

- `kubenav __complete` → alternating lines of `ID` then `name`, one pair per
  entry, sorted by ID ascending. This differs from `ls`, which sorts by name.
- `kubenav current --prompt` → three lines: display name, context, namespace.
  This is what the zsh prompt hook consumes.
- `kubenav current --get-config-name|--get-context|--get-user|--get-cluster|--get-namespace`
  → a single value (namespace falls back to `default`). Use these for prompts
  and scripts.
- `kubenav __command_metadata commands|flags CMD` → static completion metadata.

`kubenav -e` prints only the path on stdout. In wrapper mode the plugin
consumes an internal `KSWITCH-ENV` prefix line; do not build on that prefix.

## Namespace switching

`kubenav ns` opens a picker that renders immediately from local candidates and
refreshes from `GET /api/v1/namespaces` in the background. When the cluster is
reachable the server list is authoritative; otherwise it falls back to
namespaces known locally plus `default`, and shows the reason (permission
denied, timeout, external authentication, …). `kubenav ns NAME` switches
directly.

The change is persisted into the managed YAML of the effective entry, so every
terminal using that entry sees it. ID, group, tags, description, and probe
history are preserved; only the digest and namespace change.

Requirements: the effective config must be a managed entry (not a kubeconfig
outside the library), and the entry must still match its recorded digest. If the
YAML was edited outside KubeNav, `ns` refuses with `managed entry changed
outside kubenav; retry the namespace switch`; restore the entry or re-import
with `--refresh`. `kubenav ns NAME` works offline and validates only the name
(DNS-1123); it does not verify that the namespace exists, so a typo is written
through.

## Probe semantics

`probe` answers **"is the API server usable"**, not "what identity am I".

- The status column is decided by `GET /version`: `available` (`可用` in the
  Chinese UI), `authentication failed`, `permission denied`, `TLS error`,
  `network unavailable`, `timeout`, `invalid config`, `service response
  invalid`, `unexpected service HTTP status`, or `external authentication
  required`.
- The identity column is informational: `SelfSubjectReview` is attempted as
  `v1 → v1beta1 → v1alpha1` only on `404/405/410`. "identity review API
  unavailable" on older clusters is **not** a failure.
- A row fails only when the service is unavailable or identity returns `401`.
- `ls` shows the last persisted service status and never performs network I/O.

## Import and compatibility

- Local import embeds referenced CA/cert/key/token files; SSH import reads them
  on the remote host. Import never rewrites the source file or the default link.
- `--no-edit` skips only the metadata editor. The write still asks for
  confirmation, and there is no `--yes` flag.
- Imports are deduplicated by managed YAML digest: identical YAML is skipped as
  `identical to` an existing entry. Renaming the display name does not create a
  new entry; the YAML itself must differ. To copy an entry just to change its
  namespace, change the context name as well, otherwise the copy is skipped.
- `--refresh` keeps ID, path, and management metadata, clears stale probe
  results, and refuses if the directory changed since preview.
- Old `config-*` files are imported by `--legacy` without being moved.
- KubeNav never runs kubeconfig `exec`/`auth-provider` programs during import,
  probe, backup, or namespace listing.

## Safety and recovery

- Managed YAML is owned by KubeNav. A hand edit breaks the digest: `use`
  reports a checksum/digest mismatch, `ls`/`show` mark the entry `invalid
  config`, and `ns` reports `managed entry changed outside kubenav; retry the
  namespace switch`. `current` still reads and prints the hand-edited file with
  exit 0, so it does not prove the entry is valid. Restore from backup or
  re-import with `--refresh`; do not keep editing by hand.
- `backup` produces a mode-`0600` unencrypted archive containing credentials.
  It refuses to overwrite. `restore` only accepts a nonexistent/empty target and
  validates before publishing; it never changes the global default.
- Deleting the current global default is refused; switch away first.
- Before any destructive step, prefer `show`/preview output and an explicit
  backup path the user chose.

## zsh integration

The plugin (`kubenav.plugin.zsh`, installable as an Oh My Zsh custom plugin)
defines the `kubenav` wrapper that applies `-e`, a `precmd` hook publishing
`KUBE_PS1_CLUSTER/CONTEXT/NAMESPACE` for prompts, and completion. Without the
plugin, `-e` still prints a path but cannot modify the parent shell. If the
prompt shows stale values, check that the plugin is loaded after other
kube-ps1/kswitch hooks and that `kubenav current --prompt` works standalone.

## Judgment calls

These situations have no single flag that does the right thing; decide based on
the user's real intent.

- **"Change the namespace only for this terminal."** Not supported as such:
  `ns` writes the shared managed entry, so every terminal using that entry
  changes with it. If the user truly needs isolation, propose either a separate
  entry for that namespace (copy the YAML with a different namespace and context
  name, import it, then `-e` it) or a temporary kubeconfig copy exported for
  that shell only. Say the limitation first; do not silently run `ns`.
- **"I switched the default but another terminal still shows the old cluster."**
  That terminal almost certainly has an exported `KUBECONFIG` (typically from an
  earlier `-e`). `KUBECONFIG` outranks the global symlink. Fix by `unset
  KUBECONFIG` there, or switch that session explicitly.
- **Probe identity column shows "interface unavailable".** The cluster lacks
  `SelfSubjectReview` (common on 1.27 and older). It is informational: the
  service is still reported available and the command exits 0. No action needed.
  Only `authentication failed` (401) means the credentials are unusable.
- **"available" is not "everything works".** It proves the API server answered
  and the version call succeeded. Authorization, RBAC, and workload access are
  outside what probe checks.
- **Bulk or irreversible work.** Before `--legacy` migration, refresh, restore,
  or delete, take a `backup` to a path the user chooses and show a preview.
  Prefer refusing over guessing when a digest mismatch or a non-managed config
  appears.

## Troubleshooting

- Switch appeared to do nothing: `kubenav current` and `echo $KUBECONFIG`.
  An exported session config shadows the global default.
- `default kubeconfig is not a symlink`: `~/.kube/config` is a regular file;
  preserve or move it before switching.
- `digest mismatch` / `managed entry changed outside kubenav`: the managed YAML
  was edited outside KubeNav. `use` and `ns` refuse; `current` may still print
  the edited file (exit 0), and `ls`/`show` show `invalid config`. Restore the
  entry from a backup or re-import with `--refresh`; do not hand-edit.
- `current` shows an unmanaged config: `KUBECONFIG` points outside the library;
  `current` can still read it, but `ns` and managed operations require switching
  to a managed entry first.
- Probe shows `identity review API unavailable`: cluster lacks the review API;
  service is still reported available and the command exits 0.
