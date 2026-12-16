# terminax

A tiny process panel with a live console and a command runner. One instance is
one start command, one stop command and everything its process prints.

terminax is the small sibling of [amcl](https://github.com/fovlin/amcl): the same
neutral web surface, one blue accent, a sidebar and a dark console, without the
game launcher around it. The interface is trilingual (English, Simplified
Chinese and Traditional Chinese), like amcl.

## Model

```text
instance
├── name
├── working_dir     optional; defaults to the home directory
├── start_command   executable and arguments
└── stop_command    written to the process stdin when stopping
```

- The start command is split into an executable and arguments without invoking
  a shell. Whitespace separates arguments; single and double quotes group
  arguments. It runs inside the instance working directory; a leading `~` is
  expanded for the terminax user. Pipes, redirections, globs, variable expansion and
  `cd ... && ...` are not interpreted. To use shell features, invoke a shell
  explicitly, for example `/bin/sh -c '...'` on Unix or `cmd /C "..."` on
  Windows.
- An empty working directory is stored as the home directory; `~` and
  `~/path` are still expanded for the terminax user.
- Stopping writes the stop command to the process standard input and waits up
  to 10 seconds. If the process is still alive, the whole process tree is
  killed.
- The console shows the merged stdout and stderr, keeps the last 2000 lines in
  memory, and forwards anything typed in the input row to the process stdin.
  Use ↑/↓ in the input row to recall recent console input, including after a
  refresh.
- The Commands tab runs one-off commands in the instance working directory and
  streams their output back to the browser.
- The Files tab browses the working directory, creates files and folders,
  renames and deletes entries, and edits UTF-8 text files up to 2 MiB. Binary
  files are refused, and all paths stay inside the workspace. Directory
  downloads are streamed as ZIP archives. File operations use terminax's own
  filesystem permissions of the terminax process.
- There is no persistence of running processes: restarting terminax terminates
  its children. It never adopts processes it did not start.

Instances live in `instances.json` inside the data directory:

```json
{
  "instances": [
    {
      "name": "survival",
      "working_dir": "/srv/minecraft",
      "start_command": "java -Xmx4G -jar server.jar nogui",
      "stop_command": "stop",
      "created_at": "2026-12-15T10:00:00Z"
    }
  ]
}
```

## Build

Go 1.27 or newer is required.

```bash
go build -o terminax .
./terminax --help
```

`./build.sh` cross-compiles and packs six release archives into `build/`
(linux, windows and darwin on amd64 and arm64). Each archive contains the
binary, `README.md`, `LICENSE`, `THIRD_PARTY.md` and the third-party license
texts; no raw binaries are left behind.

## Login and users

terminax always requires a username and password. Create or update a user
before starting the panel:

```bash
./terminax passwd admin                            # default data directory
./terminax passwd admin --data-dir /srv/terminax   # same --data-dir as the panel
printf '%s\n' 'secret' | ./terminax passwd admin   # non-interactive stdin
./terminax users                                   # list panel users
./terminax deluser admin --data-dir /srv/terminax   # remove a user
```

`terminax passwd` adds a new user or updates one password while keeping all
other users. `terminax users` prints the sorted usernames, one per line, and
`terminax deluser` removes one user while keeping the rest.

`--data-dir` is optional: without it every command uses `os.UserConfigDir()`
plus `/terminax` (usually `~/.config/terminax` on Linux,
`~/Library/Application Support/terminax` on macOS, `%AppData%\terminax` on
Windows). If the panel is started with `--data-dir /srv/terminax`, pass the
same directory to `passwd`, `deluser`, `users`, `reload` and `stop`.

The password must be at least 8 characters. `auth.json` inside the data
directory is a JSON object keyed by username; each value stores a random salt
and a PBKDF2-HMAC-SHA256 hash (600,000 iterations, file mode `0600`); plaintext
passwords are never saved.

- The browser receives an HttpOnly, SameSite=Lax session cookie valid for 7
  days (sliding while in use). Sessions live in memory, so restarting terminax
  logs everyone out, and changing one user's password invalidates that user's
  sessions after reload.
- Failed logins are limited to 10 per source address per 5 minutes.
- `GET /api/health` and the login page assets stay public; every other panel
  page and API endpoint requires a session.
- Users are cached in memory after startup; run `terminax reload` after
  `terminax passwd` to apply account changes without restarting the daemon.

## Run

`terminax` starts itself as a background daemon and returns; `terminax run` is
the same command. `terminax serve` stays in the foreground (useful for service
managers or debugging).

```bash
./terminax passwd admin --data-dir /srv/terminax
./terminax --data-dir /srv/terminax --addr 0.0.0.0 --port 23333
./terminax run --data-dir /srv/terminax --addr 0.0.0.0 --port 23333
./terminax reload --data-dir /srv/terminax   # reload instances.json and credentials
./terminax stop --data-dir /srv/terminax     # stop the daemon and its child processes
./terminax serve --port 23334                # foreground
```

The daemon keeps its PID, listening address and a random control token in
`terminax.pid` (mode `0600`) and appends logs to `terminax.log` inside the data
directory. `reload` re-reads `auth.json` and `instances.json` without
restarting: running processes keep running with updated definitions, new
instances appear, instances removed from the file are terminated, and command
sessions for removed instances are dropped.

```text
--addr <ip>       listen address (default 127.0.0.1)
--port <port>     listen port (default 23333)
--data-dir <dir>  data directory (default os.UserConfigDir()/terminax)
--version         print version
--help            show help
```

terminax refuses to start until at least one user is configured. It binds to
loopback by default; when exposing it on a non-loopback address, put a TLS
reverse proxy in front so the password, session cookie and daemon control token
are not sent over plain HTTP. The command runner executes arbitrary commands
with the permissions of the terminax process.

## Commands

The instance panel has Console and Commands tabs. Commands runs one stateless
command at a time in the instance working directory, splitting the string into
argv and starting it directly. The command is owned by the daemon, not by the
HTTP request, so a page refresh or network drop does not kill it; the browser
streams the session over SSE and reattaches to its buffered output. There is no
persistent shell: shell state, pipes, redirections, glob expansion and
environment substitution are not available. Invoke a shell explicitly when needed, such as
`/bin/sh -c '...'` or `cmd /C "..."`.

- Output retains the last 2048 lines per instance across commands and page
  refreshes, including command and exit markers.
- stdout and stderr keep separate streams; successful exits stay quiet and only
  a non-zero exit code is shown. Commands that do not exist fail before a
  process starts.
- While a command runs, its stdin is a pipe: the input row switches from Run to
  Send and each submitted line is written to the command's stdin, so line-based
  interactive programs work. Full-screen terminal programs such as vim are
  still not supported.
- Only one command runs per instance at a time; Stop cancels it, while leaving
  the page only closes the stream.
- Run a command again with ↑/↓ from the per-instance history.
- The Clear button sits at the right of the Console/Commands tabs and clears
  the active output; clearing either tab also drops its buffered history.

## Files

The Files tab is scoped to the instance working directory. All file API paths
use URL semantics: `/` is the workspace root and `/other` is another entry.
The backend converts URL paths to internal workspace paths with
`files.ParseURLPath` and formats them back with `files.URLPath`; internal
`files.Clean` only handles relative workspace paths. Backend access goes
through `os.Root`, so OS absolute paths, `..` segments and symlinks escaping
the workspace are rejected. Read-only operations may follow links that stay
inside the workspace; edits, copies and permission changes reject symlinks,
while rename and delete act on the link itself.

Copy and move take a batch request with a source directory, entry names and a
destination directory: `{"path": "/", "names": ["..."], "to": "/dest"}`. Both
`path` and `to` are workspace URL paths; the destination directory must already
exist.

Each row has a `⋯` menu (Details, Download, Copy, Move, Delete) and a pencil
menu (Edit file, Rename, Change permissions). Rows also have checkboxes; the
selection bar offers Copy, Move and Delete for several entries at once. Nothing
is loaded until an action is used; the editor opens only after the backend
accepts the file.

- Text files up to 2 MiB can be edited; larger files and files containing NUL
  bytes or invalid UTF-8 are rejected before the editor opens.
- Deleting a directory removes its contents recursively after confirmation.
- File operations run with the terminax process's filesystem permissions.

## Third-party software

terminax uses [opt](https://github.com/fovlin/opt) for global flags,
golang.org/x/sys for Unix process signals, and
golang.org/x/term for reading passwords without echo. See `THIRD_PARTY.md` for the full list and license
texts.

## API

| Method | Path | Description |
| --- | --- | --- |
| `POST` | `/api/login` | sign in with username and password; sets the session cookie |
| `POST` | `/api/logout` | invalidate the current session and clear its cookie |
| `GET` | `/api/state` | version, data directory and every instance with its state |
| `GET` | `/api/events` | SSE stream of instance status changes |
| `GET` | `/api/instances` | instance list |
| `POST` | `/api/instances` | create an instance |
| `PUT` | `/api/instances/{name}` | edit name, working directory, start or stop command |
| `DELETE` | `/api/instances/{name}` | delete a stopped instance |
| `POST` | `/api/instances/{name}/start` | start the process |
| `POST` | `/api/instances/{name}/stop` | send the stop command, then kill after 10s |
| `POST` | `/api/instances/{name}/input` | write one line to the process stdin |
| `GET` | `/api/instances/{name}/console` | SSE stream of console lines and state |
| `POST` | `/api/instances/{name}/console/clear` | clear the buffered console lines |
| `POST` | `/api/instances/{name}/exec` | start a command and return its session snapshot |
| `GET` | `/api/instances/{name}/exec?after=` | read a session snapshot and output lines |
| `GET` | `/api/instances/{name}/exec/stream?after=` | SSE stream of session output and state |
| `DELETE` | `/api/instances/{name}/exec` | cancel the current command |
| `POST` | `/api/instances/{name}/exec/clear` | clear the buffered command output |
| `POST` | `/api/instances/{name}/exec/input` | write one line to the running command's stdin |
| `GET` | `/api/instances/{name}/files?path=` | list a workspace directory |
| `POST` | `/api/instances/{name}/files` | create a file or directory |
| `DELETE` | `/api/instances/{name}/files?path=` | delete a file or directory tree |
| `POST` | `/api/instances/{name}/files/rename` | rename one entry |
| `GET` | `/api/instances/{name}/file?path=` | read an editable text file |
| `PUT` | `/api/instances/{name}/file` | save an editable text file |
| `GET` | `/api/instances/{name}/files/details?path=` | metadata without loading content |
| `GET` | `/api/instances/{name}/files/download?path=` | download a file |
| `POST` | `/api/instances/{name}/files/copy` | copy entries into a destination directory |
| `POST` | `/api/instances/{name}/files/move` | move entries into a destination directory |
| `PUT` | `/api/instances/{name}/files/mode` | change permission bits |

Running instances can be edited and renamed; changed start commands apply the
next time the process starts, while stop commands apply immediately. Instances
cannot be deleted while their process is running.

## License

GPL-3.0. See `LICENSE`.
