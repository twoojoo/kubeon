# Reference

Everything Kubeon does, area by area. `?` or F1 in the app lists every shortcut.

| Area | What |
|---|---|
| Navigation | Lens-like sidebar (Workloads, Config, Network, Storage, Access Control, CRDs by group), context & namespace pickers |
| Multi-cluster | Several clusters open at once in a bar on the left edge (click, Ctrl+1…9, `ctx <name>`, `+`): each keeps its own tabs, namespace, dock and assistant chat. Clusters off screen stay connected — shells, logs, tunnels and health notifications keep running, only their tables pause. Open clusters are restored on the next start, pinned tunnels included (`--context` opens just that one); right-click an icon to reconnect or close it |
| Tables | k9s renderers/colorers, live informer updates, virtualized rows (2k rows ≈ 3 ms/frame), click-to-sort, k9s filters (regex, `-f` fuzzy, `!` inverse, `-l` labels), wide mode |
| Details | Drawer with overview, metrics, describe and YAML; in-place edit with a diff and a server-side dry run before applying |
| Usage history | CPU, memory and network of pods, workloads and nodes over 1 hour, 6 hours, 24 hours or 7 days (Metrics tab of the drawer, and of all the nodes in the overview), read from the Prometheus-compatible server of the cluster through the API server. It is found by its labels; another service can be set per context in the preferences as `namespace/service:port/path` |
| Dock | Log streaming (multi-container, follow, search, wrap, timestamps), pod shell (exec + VT emulator) |
| Actions | Delete (with force), scale, rollout restart, port-forward (`pf` lists/stops) |
| Nodes | Cordon / uncordon, drain (ignore DaemonSets, delete emptyDir, force) |
| Logs+ | Multi-pod streams for deployments/sts/ds/jobs/services with per-pod tags, JSON pretty-print (level/msg/fields), level filter, download to `~/Downloads` |
| Secrets | Decoded data tab, per-key reveal/copy, copy all as `.env`, download `.env` (mode 600) |
| Helm | Releases, history (enter), values (user/computed), rollback, uninstall |
| XRay | k9s dependency tree for deploy/sts/ds/rs/svc/pods as collapsible tree or pannable graph |
| Safety | Per-context policies: **protected** (auto-detected for names like `prod`/`production`/`prd`/`live`) adds a red frame, a PRODUCTION badge and type-the-name confirmation for every change, and asks before opening a port-forward tunnel (pinned tunnels restored on connect are listed in the notification bell); **read-only** blocks edits, deletes, scaling, shells and assistant actions — port-forwards stay allowed: they change nothing in the cluster (Kubernetes RBAC on `pods/portforward` still applies) |
| Selection | Ctrl+click, Shift+click, `space`, Ctrl+A; bulk delete/restart/cordon with one confirmation; right-click context menu with every action for the row (or the selection) |
| Workspace | Tabs (Ctrl+T / Ctrl+W / Ctrl+Tab, middle click closes, right-click for duplicate / close others / close to the right), bookmarks of resource+namespace+filter (`m`, sidebar section, `:bm`), port-forward manager (`:pf`, or click the tunnel counter in the status bar): name tunnels, pin them to re-open on connect (they follow the resource, so a deployment survives pod restarts; a tunnel opened on a pod is pinned on its workload, a service or only that pod), open tunnels reconnect on the same local port when their pod is replaced, open in browser |
| Appearance | Dark and light themes (title bar toggle, `:theme`), preferences panel (Ctrl+, or gear); sidebar, details and assistant panels resize by dragging their edge, Ctrl+B hides the sidebar |
| Notifications | Health watcher (CrashLoop/ImagePull/OOM, node NotReady, deployment degraded/rollout complete) → desktop notifications (D-Bus on Linux, Notification Center on macOS, toasts on Windows) + in-app bell, for every open cluster; clicking an event opens the resource on its cluster |
| Overview | Nodes, pods by status, deployments health, CPU/memory requests (+usage with metrics-server), usage history of the nodes (with Prometheus), warning events |
| Keyboard | k9s style: `:` / Ctrl+K command palette (`po`, `deploy`, `ns demo`, `ctx …`, `pf`), `/` filter, `j/k`, `enter`, `l` logs, `p` previous logs, `s` shell, `d` describe, `y` yaml, `e` edit, `shift+f` port-forward, `r` restart (drain on nodes), `c`/`u` cordon/uncordon, `x` xray (decode on secrets), `v` helm values, `a` assistant, `b`/`esc` back, `ctrl+d` delete, `w` wide, `n` namespace, `0` all namespaces; palette: `xray deploy`, `helm`, `notify`. `?` or F1 lists every shortcut. In a shell all keys go to the program (Esc, Ctrl+W, Ctrl+K…): `shift+esc` leaves it, Ctrl+Shift+P opens the palette, Ctrl+Shift+C / V copy and paste, the wheel or Shift+PgUp / PgDn scroll back |

## Assistant (AI)

Right-side panel (`a`, the **Assistant** button in the title bar, or `:ai <question>`)
that troubleshoots the cluster with read-only tools: overview, list, YAML, describe,
events, logs (multi-pod, previous, grep) and XRay. Changes are only **proposed**
(`scale`, `restart`, `delete`, `apply`, `cordon`, `uncordon`) and run after you approve
them in a confirmation dialog.

| Provider | API | Key |
|---|---|---|
| Anthropic (Claude, default `claude-opus-5-5`) | official `anthropic-sdk-go`, streaming, server-side refusal fallback | `$ANTHROPIC_API_KEY` / `ant auth login` |
| OpenAI, Google Gemini, Mistral, Groq, OpenRouter, DeepSeek, xAI | OpenAI Chat Completions (`openai-go`) | `$OPENAI_API_KEY`, `$GEMINI_API_KEY`, … |
| Ollama, LM Studio, vLLM, llama.cpp, LocalAI (local) | OpenAI-compatible endpoint | none |

Settings (gear icon) store provider, model, endpoint and optionally a key in
`~/.config/kubeon/ai.json` (mode 600); models can be listed from the endpoint. The
assistant can be disabled per kube context.

Privacy: Secret values are never sent (data/stringData replaced, keys kept); env
vars with sensitive names, bearer tokens, passwords in URLs/logs, JWTs, cloud and
VCS tokens and PEM private keys are redacted from every tool output.

Local models need reliable tool calling (e.g. Llama 3.1 8B+, Qwen 2.5 7B+); very
small models may describe tool calls instead of making them — Kubeon executes
well-formed JSON calls written as text, but larger models give far better answers.

## Updates

Release builds check the latest release of `twoojoo/kubeon` daily (Preferences → Updates, or *Check
now*). A newer version shows in the status bar; *Update now* downloads it,
verifies it and replaces this copy in place, then restarts:

| Installed as | Update |
|---|---|
| AppImage, `tar.gz` binary, portable Windows `kubeon.exe`, macOS `Kubeon.app` | in place, when the location is writable |
| `.deb` / `.rpm` | the package is verified and installed as root after your system asks for the administrator password (polkit); without polkit, the download page opens |

Every download must match `SHA256SUMS.txt`, and that file must carry a valid
ed25519 signature (`SHA256SUMS.txt.sig`) from the Kubeon release key whose
public half is built into the app (`internal/update`). Unsigned or foreign
releases are never installed. CI signs releases with the secret
`UPDATE_SIGNING_KEY` (`go run ./scripts/signsums keygen <file>` creates a key
pair; keep the private key safe — losing it means existing installs can no
longer update themselves). Dev builds never check for updates.
`KUBEON_UPDATE_URL` points the check at another release endpoint.

## Third-party licenses

Every package ships `THIRD_PARTY_NOTICES.txt` (`make notices`): the license of
each linked dependency, the vendored k9s (Apache-2.0) and Gio (Unlicense)
with the list of Kubeon's modifications, and the MPL-2.0 source note.

