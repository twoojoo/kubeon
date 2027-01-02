<div align="center">

<!-- the suffixes follow the theme chosen on GitHub; <picture> follows the system's -->
<img src="docs/img/wordmark/kubeon-on-light.svg#gh-light-mode-only" width="380" alt="Kubeon">
<img src="docs/img/wordmark/kubeon-on-dark.svg#gh-dark-mode-only" width="380" alt="Kubeon">

# The speed of k9s, in a native Kubernetes IDE

[![release](https://img.shields.io/github/v/release/twoojoo/kubeon?label=download)](https://github.com/twoojoo/kubeon/releases/latest)
[![ci](https://github.com/twoojoo/kubeon/actions/workflows/ci.yml/badge.svg)](https://github.com/twoojoo/kubeon/actions/workflows/ci.yml)
[![license](https://img.shields.io/badge/license-GPL--3.0--or--later-blue)](LICENSE)

**[Website](https://twoojoo.github.io/kubeon/)** · **[Download](https://twoojoo.github.io/kubeon/download/)** · **[Reference](docs/reference.md)** · **[Kubeon vs Lens](https://twoojoo.github.io/kubeon/kubeon-vs-lens/)**

</div>

Kubeon (pronounced *koo-bee-on*) draws the engine of [k9s](https://github.com/derailed/k9s) in a desktop
window: the same columns, filters and keys, plus a mouse, tabs, several clusters at once and editors. It is
written in Go with a GPU-rendered [Gio](https://gioui.org) UI: no Electron, no account, nothing to install
in the cluster.

![A crashing pod in Kubeon: its previous logs, the one-line fix reviewed as a diff, and the new pod running](docs/img/demo.gif)

## Install

Linux and macOS:

```sh
curl -fsSL https://twoojoo.github.io/kubeon/install.sh | sh
```

Windows, in PowerShell:

```powershell
irm https://twoojoo.github.io/kubeon/install.ps1 | iex
```

The same command updates it, and the app updates itself with [signed releases](docs/verifying-downloads.md).
Prefer a package? They are in the [releases](https://github.com/twoojoo/kubeon/releases/latest):

| OS | Packages | Notes |
|---|---|---|
| Linux x86_64 | `.AppImage`, `.deb`, `.rpm`, `.tar.gz` | glibc 2.34+ (Ubuntu 22.04, Debian 12, Fedora 35); Wayland or X11 |
| Windows 10+ x64, ARM64 | portable `.zip` | unsigned: SmartScreen asks once ("More info → Run anyway") |
| macOS 12+ universal | `.dmg`, `.zip` | not notarized: the first launch is right-click → Open, or `xattr -dr com.apple.quarantine /Applications/Kubeon.app` |

Kubeon reads `$KUBECONFIG` or `~/.kube/config` like kubectl, exec credential plugins included.

## The keys you know

| | | | |
|---|---|---|---|
| `:` command palette | `/` filter | `enter` details | `esc` back |
| `l` logs | `p` previous logs | `s` shell | `d` describe |
| `y` YAML | `e` edit | `x` XRay | `shift+f` port-forward |
| `r` restart | `ctrl+d` delete | `space` select | `?` every shortcut |

## What it does

- **Several clusters at once.** Each keeps its tabs, shells, logs, tunnels and notifications running while you look at another.
- **Logs.** One stream for all the pods of a workload, JSON as text, level filter, download.
- **Shells** in a real terminal emulator, in tabs.
- **YAML with a diff.** Every edit is reviewed and dry-run on the server before it is applied.
- **Usage history.** CPU, memory and network of pods, workloads and nodes, from the Prometheus already in the cluster.
- **Port-forwards** that reconnect when a pod is replaced, and can be pinned to reopen on connect.
- **Production safety.** Protected contexts ask to type the resource name before every change; read-only contexts block changes and shells.
- **Helm, XRay, sanitizer, RBAC explorer**, decoded secrets, node drain, bookmarks, desktop notifications.
- **Assistant**, optional: Claude, any OpenAI-compatible provider or a local model. Read-only tools, no Secret values, changes only proposed.

The [reference](docs/reference.md) has the details of each.

<table>
  <tr>
    <td width="50%" valign="top" align="center"><b>Several clusters in a window</b><br><img src="internal/site/static/img/multicluster.webp" width="100%" alt="Two Kubernetes clusters open in one Kubeon window"></td>
    <td width="50%" valign="top" align="center"><b>Usage history</b><br><img src="internal/site/static/img/metrics.webp" width="100%" alt="CPU, memory and network history of a deployment"></td>
  </tr>
  <tr>
    <td width="50%" valign="top" align="center"><b>XRay</b><br><img src="internal/site/static/img/xray.webp" width="100%" alt="Dependency graph of a deployment"></td>
    <td width="50%" valign="top" align="center"><b>Light theme</b><br><img src="internal/site/static/img/light.webp" width="100%" alt="Kubeon with the light theme"></td>
  </tr>
</table>

## How it compares

| | Kubeon | Lens Desktop | Freelens | Headlamp | k9s |
|---|---|---|---|---|---|
| Runtime | native (Go, GPU UI) | Electron | Electron | web / Electron | terminal (TUI) |
| License | GPL-3.0 | proprietary | MIT | Apache-2.0 | Apache-2.0 |
| Price | free | free tier + paid plans | free | free | free |
| Account | none | Lens ID | none | none | none |

Lens Desktop checked on 2026-12-31 ([pricing](https://lenshq.io/pricing), [docs](https://docs.lenshq.io/)).
Lens is a trademark of Mirantis, Inc. Kubeon is an independent project, not affiliated with, endorsed by or
sponsored by Mirantis. It is not affiliated with KubeOne (Kubermatic) or KubeOn (UnitVane) either. Other
product names belong to their respective owners.

## Build from source

```sh
make build            # ./kubeon
./kubeon --context my-ctx --namespace default --resource deploy
```

On Linux you need the Wayland, EGL and xkbcommon headers; for X11 and Vulkan also `libx11-dev
libx11-xcb-dev libxkbcommon-x11-dev libxcursor-dev libxfixes-dev libvulkan-dev`, and
`make build GIO_TAGS=`.

Development builds only talk to a disposable kind cluster, never to the clusters configured on your
machine: see [development](docs/development.md) and [CONTRIBUTING.md](CONTRIBUTING.md).
Vulnerabilities go through [SECURITY.md](SECURITY.md).

## License

Kubeon is free software: you can redistribute it and/or modify it under the terms of the GNU General
Public License as published by the Free Software Foundation, either version 3 of the License, or (at
your option) any later version. See [LICENSE](LICENSE). The vendored k9s engine (`third_party/k9s`)
is Apache-2.0 and Gio (`third_party/gio`) is Unlicense/MIT; third-party licenses are listed in
`THIRD_PARTY_NOTICES.txt`, shipped with every package.
