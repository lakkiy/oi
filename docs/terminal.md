# Terminal memory

With a recognized interactive terminal, positional prompts and `-p` continue
the previous conversation for the same terminal and workspace.

```sh
oi "Find the entry point"
git diff | oi -p "Does this patch affect that function?"
```

The model sees the conversation and the diff supplied through the pipe.
oi does not monitor commands run between prompts.

Directories beneath the nearest Git worktree root share a binding. Linked
worktrees get separate bindings. Outside Git, each directory is independent.
Changing back to an earlier directory restores its binding.

Identity sources, in order of preference:

1. An explicit `OI_SHELL_ID`, including for noninteractive calls.
2. The tmux server and pane IDs.
3. iTerm2, macOS Terminal or Windows Terminal session IDs.
4. On macOS and Linux, a recognized parent shell's process ID, start time
   and terminal device.

For automatic detection at least one standard stream must be a terminal
and `CI` must be unset or empty. With no reliable ID, each prompt starts
fresh. Use `oi -r ID` to select an existing session explicitly.

If your terminal reuses IDs between tabs, assign a unique ID in each new
interactive shell. For example, in an interactive zsh startup file on macOS:

```sh
export OI_SHELL_ID="$(uuidgen)"
```

Child processes inherit this variable. Use `--once` when a command should
leave your current terminal binding alone.
