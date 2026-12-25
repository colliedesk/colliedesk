# collie triage

The context file a coding agent reads about a self-hosted install ([guide](../user/triage.md), #109).
It goes on a public issue, which decides the rest.

## Decisions

- **Allow-list, never redaction.** No log line is copied. `server/internal/triage` rebuilds each
  warning, error, panic and exit line from the words the code writes (`log-messages.txt`), numbers
  within a range, values of closed sets, route patterns and error kinds. A value it does not know is
  left out. A field name is printed only if the code has it.
- **The list is generated, and gated.** `TestTriageListsEveryLogMessage` reads the code; after adding
  or changing a log message, run
  `go test ./internal/triage -run TestTriageListsEveryLogMessage -update`. A message built at run time
  cannot be listed: write it as a literal or a package constant.
- **A refused start says why.** The error formats of the startup files, and of every function and package
  variable the start entries reach, are listed too, printed with their parameters left out (the setting
  name one starts with is kept). A method called on a value is
  not followed: add its package to `startupFiles` in the gate.
- **Image, containers and log come in on stdin.** The command runs in a container, which cannot see
  Docker, and mounting the Docker socket is root on the host.
- **It never dies of what it diagnoses.** It branches before the database is opened, every probe has
  3 seconds and the whole command 5, and it exits non-zero only for a wrong flag or an output it cannot
  write.
- **No API route or MCP tool.** It runs on the host, like `config doctor`, and is needed when the
  server is down.

## Traps

- The command in the docs gathers into a variable and then pipes. Piped straight, `docker compose ps -a`
  runs beside `docker compose run` and lists the command's own one-off container as a second `server`.
- A stack frame is printed only if this binary holds that function and file name, so a log line shaped
  like a frame cannot carry a secret. A frame of a release other than the running one is left out.
- Counting the mail queues crosses workspaces (`PrivilegeTriage`): numbers only.
