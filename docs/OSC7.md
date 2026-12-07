# Reporting the current folder (OSC 7)

Tako never installs anything on a server. To open the transfer sheet in the
folder you are in, and to duplicate a tab into that folder, it listens for the
standard "current working directory" report, OSC 7:

    ESC ] 7 ; file://HOST/PATH BEL

macOS's shells send it already. Most Linux shells do not; add one of these to
the server's shell startup file (the command palette has *Copy the shell hook
that reports the current folder* to put the bash/zsh one on the clipboard):

```sh
# bash (~/.bashrc) and zsh (~/.zshrc)
__tako_osc7() { printf '\033]7;file://%s%s\033\\' "${HOSTNAME:-$(hostname)}" "$PWD"; }
if [ -n "$BASH_VERSION" ]; then PROMPT_COMMAND="__tako_osc7${PROMPT_COMMAND:+;$PROMPT_COMMAND}"
elif [ -n "$ZSH_VERSION" ]; then precmd_functions+=(__tako_osc7); fi
```

```fish
# ~/.config/fish/config.fish
function __tako_osc7 --on-variable PWD
    printf '\033]7;file://%s%s\033\\' (hostname) (string escape --style=url -- $PWD)
end
__tako_osc7
```

Paths with spaces or non-ASCII characters should be percent-encoded in the URL
(zsh and fish helpers do this; the bash line above does not, which is fine for
ordinary paths).

Check it works: duplicate the tab. The new shell should start in the folder
you are in. With no report, a local shell still can (Tako reads the process's
directory); a remote shell starts where that tab started, often your home
directory. The transfer sheet (`Ctrl+Shift+Alt+T`) uses the same report and
shows home when there is none.

New tab is different: it always starts at the machine default (local home, or
the SSH login directory) and does not follow the current folder.
