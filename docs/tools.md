# Bash

oi exposes a single model tool when Bash is enabled. A call takes a command
string and an optional integer timeout in seconds, from 1 to 86,400. The
default is 120 seconds. For example,

```json
{"command":"git status --short","timeout_s":10}
```

Each call starts a fresh non-interactive `bash -c` in the agent's working
directory. Standard input reads as EOF. Filesystem changes persist. To carry a
change of directory or variable assignment into another command, put both
in the same call. Bash must be available on `PATH`.

oi executes calls in order. The model receives combined stdout and stderr
with an exit status, or a timeout marker. On Unix, cancellation and timeouts
kill the command's process group. Processes that deliberately leave the
group can keep running. On other systems, oi terminates only the direct
process. Redirect output when intentionally starting a long-running child
so it does not keep oi's output pipes open.

## Output and context

Each call writes a separate log in
`$OI_HOME/sessions/<id>/outputs/`, where the default home is `~/.oi`. The
file holds the first 32 MiB of output. oi continues draining excess bytes
and marks the result as capped. For a log larger than 40,000 bytes, the
model receives the first and last 20,000 bytes of the saved log and its
path. Invalid UTF-8 is replaced in the displayed text.

The shell variable `OI_TRANSCRIPT` points to the editable session context.
Preserve the `history_count` field and tool call/result pairs when editing
the `messages` array. The session history remains in SQLite.

## Privileges

**Commands run with your account's permissions and without a confirmation
prompt.** Only use this mode in trusted workspaces. Set `"bash": false`
in the user configuration to disable the tool. Run untrusted work in an
isolated environment.

oi removes `BASH_ENV`, the names of configured provider and Telegram
credentials, and variable names containing `TOKEN`, `SECRET` or `API_KEY`
(case insensitive) from the child environment. This reduces accidental
disclosure. A command still has access to files, network resources and
other inherited environment variables. Command output can appear in logs,
local session history and model requests.
