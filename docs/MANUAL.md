# Tako user manual

Tako shows many servers at once. Each server (or a local shell) is a **block**
in a grid; a block can hold several **tabs**.

## First start

The welcome screen offers *Add host*, *New local terminal* and, when
`~/.ssh/config` exists, an import of it. Passwords and key passphrases are
encrypted in Tako's own file (`secrets.enc` in the config directory). Tako does
not ask the system keychain to unlock. The first connection to a host asks you
to trust its fingerprint; a **changed** key is always refused.

## Hosts

*Add host* (`Ctrl+Shift+N`, `⌘N` on macOS) takes name, tags, address, port,
user, system, sign-in methods (password, key, SSH agent, keyboard-interactive),
a jump-host chain and a proxy. Tags are matched ignoring case, so "Prod" and
"prod" are one tag. The sidebar can group hosts by tag (a host with several
tags is listed under each), as one list, or by recent use. Filter chips above
the list select tags, matching any or all of them, and include hosts with no
tag. Cmd-click (Ctrl-click on Linux) and Shift-click select hosts for adding
or removing a tag. Right-click a tag to connect its hosts as tiled blocks or
as tabs, and to sync the terminals that are open. The sidebar shows that sync
control once two of the tag's sessions are connected, or while sync is on;
before that it lives in the tag's menu and in the command palette, and it is
off until you turn it on. *Settings → Tags* renames, recolors, merges, deletes
and reorders tags; rename, merge and delete apply to every host. Right-click a
host, a tag, a block, a tab or the terminal for menus; `Ctrl+Shift+P` opens the
palette, which can filter by a tag or connect every host that carries it.

## Blocks, sync and the minimap

Open several hosts and they tile the window. Drag a divider to resize; it snaps
to ½, ⅓, ⅔ (hold `⌥` / `Alt` to move freely). *Sync* on a block mirrors your
typing to the other synced blocks; the minimap (bottom right) shows which blocks
are synced, lets you select by dragging, and reorders by dragging squares. A
block that lost its connection is paused and rejoins when it is back.

## Monitoring and files

Each block's footer shows CPU, memory and disk, and GPU when the machine
reports one (`nvidia-smi` or `rocm-smi` on Linux; on a Mac, `ioreg` for the
built-in GPU and `nvidia-smi` when it returns cards). Click the resource
readings for the monitor page; the path
at the other end of the footer opens the file manager at that shell's
directory. A local terminal shows this computer, and an SSH block shows that
server. Nothing is installed on the server. *Files* (`Ctrl+Shift+Alt+E`) opens
the same panel, docked beside the terminal (under it when the window is
narrow) so the shell stays usable: a host's menu always starts at that
host's home, and the footer, the block menu, the palette and the shortcut
start at the session directory. Drag either divider to resize; maximize
fills the stage and restore puts the split back. Text files open in editor
tabs inside the panel (UTF-8, up to 8 MiB). *Transfer files…*
(`Ctrl+Shift+Alt+T`) stays the copy queue: upload and download from the
file manager join that queue.

## Settings (`Ctrl+Shift+,`)

| Page | What it holds |
|---|---|
| General | Language (system, English, 简体中文), appearance (system, light, dark), compact blocks. Applied at once. |
| Tags | Rename, recolor, merge, delete and reorder tags, with a host count on each. |
| Terminal | Color scheme (Tako follows the appearance; Solarized Dark / Light, Dracula, Nord, One Dark, Gruvbox Dark, Tokyo Night; import an iTerm2 `.itermcolors`; right-click an imported scheme to remove it), font size, copy on select, keep text readable. Terminals recolor live. |
| Connection | Keepalive interval for hosts that do not set their own. |
| Monitoring | On / off, sample interval, amber and red thresholds. |
| File transfer | Parallel transfers, same-name policy, verification, direct server-to-server copies. |
| Data | Export hosts (no secrets), import hosts from Xshell, SecureCRT, Termius or Tako ([IMPORT.md](IMPORT.md)), where the files live. |
| About | Version, updates, crash notice, **Copy diagnostics**. |

## Moving to another computer

*Data → Export hosts* writes a file with hosts, tags and jump chains and no
password or key passphrase. Import it on the other computer and enter each
password once.

## Updates

Tako checks GitHub Releases and verifies the signature before installing
(*About → Check for updates…*). Installers are **not** code-signed: on macOS
right-click the app and choose Open the first time; on Windows choose *More info
→ Run anyway*.

## When something goes wrong

- A crash leaves a report in the logs folder; the next start says so in
  *About*. *Copy diagnostics* puts a scrubbed report (version, system, recent
  log lines, no passwords, keys, host names or addresses) on the clipboard. Read
  it before pasting it into an issue: the scrubbing is a safety net, not a
  guarantee.
- Folders: *Data → Folders* shows where settings, hosts and logs are.
- Encoding is UTF-8 only. If a server prints garbage, set its locale to a UTF-8
  one (`LANG=en_US.UTF-8`).

## Keyboard and accessibility

Every control can be reached with `Tab` / `Shift+Tab` and activated with
`Enter` or `Space`; `Esc` closes the window or palette on top. Controls expose
roles and names to screen readers. Input methods (Pinyin, Japanese, Korean)
compose in text fields and in the terminal, with the candidate window at the
cursor. All shortcuts: [SHORTCUTS.md](SHORTCUTS.md).
