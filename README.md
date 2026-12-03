<div align="center">
  <a href="https://vertracloud.app">
    <picture>
      <source media="(prefers-color-scheme: dark)" srcset="https://vertracloud.app/brand/github-banner.png">
      <source media="(prefers-color-scheme: light)" srcset="https://vertracloud.app/brand/github-banner-light.png">
      <img src="https://vertracloud.app/brand/github-banner-light.png" alt="Vertra Cloud" width="1200">
    </picture>
  </a>
</div>

# Vertra Cloud CLI

[![License: MIT](https://img.shields.io/badge/license-MIT-blue.svg)](LICENSE)

Official command-line tool for [Vertra Cloud](https://vertracloud.app): deploy applications, follow logs live and manage databases, snapshots and workspaces from your terminal.

- Single binary for macOS, Linux and Windows — no Node.js or other dependencies.
- Human-friendly tables by default, `--json` on every command for scripts and CI.
- English, Portuguese and Spanish.

## Installation

**macOS and Linux**

```bash
curl -fsSL https://cli.vertracloud.app/install | sh
```

**Windows (PowerShell)**

```powershell
irm https://cli.vertracloud.app/install | iex
```

The installer downloads the latest release for your system and processor (x64 or ARM), verifies its SHA-256 checksum and adds `vertra` to your `PATH`. Run it again to update.

| Variable | Effect |
|---|---|
| `VERTRA_VERSION` | Install a specific version, e.g. `v0.2.0`. |
| `VERTRA_INSTALL_DIR` | Install somewhere else. Defaults to `~/.vertracloud/bin` (`%USERPROFILE%\.vertracloud\bin` on Windows), next to your config. |

Prefer to do it by hand? Download the archive for your platform from [Releases](https://github.com/vertracloud/cli/releases), check it against `checksums.txt` and put `vertra` on your `PATH`. The installer scripts are in [`scripts/`](scripts).

## Getting started

```bash
vertra auth login     # paste an API key created in the dashboard
vertra doctor         # check the project before sending it
vertra deploy         # upload the current directory
vertra logs --follow  # follow the output live
```

While a zero-downtime deploy prepares the new version, `vertra logs --follow` also shows its output, with each line labeled `[New version]` (`[Nova versão]` in Portuguese, `[Nueva versión]` in Spanish); the version that is serving keeps its lines unlabeled.

The platform's own notes in that stream (dependency install, build, deploy discarded or restarted without the zero-downtime path, auto-restart, image pull and so on) are printed as readable messages in the CLI language, prefixed with `[Vertra]`; anything the CLI does not recognize is printed as it came, and the stream's own housekeeping messages are hidden.

`vertra app metrics` and `vertra db metrics` list below the table the restarts, automatic restarts and failures (with "out of memory" when that was the cause) that happened in the period; `--json` carries them as `events` in each point.

Your key is stored in `~/.vertracloud/config.json`, readable only by your user. In CI, set `VERTRA_API_KEY` instead; it takes priority over the saved key.

## Commands

| Command | What it does |
|---|---|
| `vertra auth login\|whoami\|logout` | Connect and inspect your account. |
| `vertra app ...` | List, inspect, start, stop, restart, deploy, configure and delete applications; releases and rollback; region moves (`app moves`); logs, metrics, Web Analytics (`app analytics`, `errors`, `performance`, `requests`), environment variables, files and domains. |
| `vertra image ...` | Docker images: build from a folder or `.zip`, list, inspect, rename and describe, rebuild, build logs, create apps from an image and delete. |
| `vertra template ...` | Templates: browse the catalog, check a manifest folder, use a template (deploy), create private templates and share links. |
| `vertra stack ...` | Stacks (apps, databases and Blob folders created together by a template): list, inspect, rename, update to a newer template version and delete. |
| `vertra db ...` | Create and manage databases, credentials and certificates. |
| `vertra projects` | Applications and databases in one table, with live status. |
| `vertra snapshot ...` | List, create, download and restore snapshots, and follow their jobs. |
| `vertra workspace ...` | Workspaces, members, invites and roles. |
| `vertra folder ...`, `vertra favorite ...` | Organize your resources. |
| `vertra blob ...` | Blob Storage: list, upload (with a progress bar), download, delete, create temporary links and check usage. |
| `vertra link [<id>]`, `vertra unlink` | Tie the current directory to an application. |
| `vertra doctor`, `vertra zip` | Check and package the project locally. |
| `vertra lang <pt\|en\|es>` | Change the CLI language. |
| `vertra status` | Platform status. |

`vertra app commit [<id>] [-m <message>]` sends a commit message with the upload, shown in the deploy history (up to 500 characters). Without `-m`, the CLI uses the subject of the last git commit in the folder, if there is one; otherwise the upload has no message.

### Docker images

```sh
vertra image build --name my-image [--description <text>] [--context <folder|.zip>] [--workspace <id>]
vertra image list [--workspace <id>]
vertra image get <id>
vertra image update <id> [--name <name>] [--description <text>]
vertra image rename <id> <name>
vertra image rebuild <id> [--context <folder|.zip>] [--from-source] [--workspace <id>]
vertra image logs <id> [--follow] [--version <id>]
vertra image deploy <image-id> --name my-app --ram 512 [--web] [--port 3000] [--subdomain my-app] [--env KEY=VALUE]
vertra image delete <id> [--yes]
```

`--context` takes a folder or a `.zip` (default: the current folder). A folder is packed for you: `.dockerignore` is honored (patterns, `!` exceptions and comments), the root `Dockerfile` is always kept, `.env*` files are never sent (not even with `!.env`) and symlinks are skipped. A `.zip` is sent as it is, and the server filters out `.env`. The CLI refuses a context over 100 MB before uploading anything. `build` and `rebuild` return as soon as the build starts: follow it with `vertra image logs <id> --follow`.

`image rebuild` has two forms. By default it uploads the current folder (or the folder or `.zip` given with `--context`) and replaces the context, as before. With `--from-source` nothing is uploaded and the API rebuilds from the current source: the tip of the linked GitHub branch, or the stored context of the latest build (even one that failed, so it is also how you retry a failed build). `--from-source` cannot be combined with `--context`. Both forms count toward the hourly deploy limit and both are refused while another build of the image is running. Apps restart after a rebuild only when the image has `auto_update_apps` on.

`--description` (up to 128 characters) is optional. `image update` renames the image and/or changes its description without building anything (apps keep running); an empty `--description ""` removes the description, and `image rename <id> <name>` is a shortcut for `update --name`. A name already used by another of your images is refused.

`image deploy` creates an app that runs the image; `--port` and `--subdomain` only apply with `--web`, and `--env` can be repeated. `image delete` also deletes the apps created from the image, so without `--yes` it asks you to type the image name (with `--json` or without a terminal it fails with `CONFIRMATION_REQUIRED`).

`vertra commit` on an app created from an image works as on any app; the server decides what happens to the image.

### Templates

```sh
vertra template list [--search <text>] [--category <c>] [--origin vertra|community|private] [--tag <t>] [--fits] [--sort recommended|popular|newest|name] [--page N] [--limit N] [--workspace <id>]
vertra template info <slug|id>
vertra template versions <slug|id>
vertra template categories
vertra template validate [<folder>]
vertra template deploy <slug> --name my-app [--set <question>=<value>] [--service <service>.<name|ram|subdomain>=<value>] [--version <v>] [--folder <id>] [--workspace <id>] [--yes] [--no-wait]
vertra template deploy --share <link|token> --name my-app [...]
vertra template create [<folder>] [--workspace <id>] [--template <id>] [--changelog <text>] [--changelog-en <text>] [--changelog-es <text>]
vertra template share <template-id> [--mode use|full_copy] [--max-uses N] [--expires-days N]
vertra template share list <template-id>
vertra template share revoke <template-id> <link-id>
```

`validate` reads `vertracloud.template.yaml` from the folder (or the file itself) and checks it with the API without creating anything. Every finding is printed with its file, line, manifest path and code; the command exits with a failure status when there is at least one, and with `--json` it prints `{ valid, file, issues: [{ path, code, message, line }] }`.

`deploy` asks the questions of the template in the terminal (secrets are typed without echo). Answer them ahead with `--set <question>=<value>` (repeatable); with `--yes`, with `--json` or without a terminal nothing is asked, a required question without an answer fails the command listing every missing one, and `--name` is required. Questions generated by the platform are not asked. While the job runs, the steps are shown on stderr; at the end the outputs are printed. An output marked as secret or shown once appears only in that run: save it. `--service <service>.ram=2048` (also `.name` and `.subdomain`) sets the choices per service. Each call sends an idempotency key, and `--no-wait` returns as soon as the job starts. `--share` takes the link or the token of a share link instead of a catalog slug; a link in full-copy mode gives a template, not a deploy, so the CLI refuses it there.

`create` packs the folder of every service whose `source` is `type: code` (the `source.path` of the service, relative to the manifest folder and never outside it) and creates a private template, or a new version of the template given with `--template`. Each service is packed as a zip of up to 100 MB: `.vertraignore` is honored (or `.dockerignore` when there is no `.vertraignore`; same pattern rules), `.env*` files, `.git`, `.vertra` and symlinks are never sent. Services that run an image of your account need no zip. If the API finds a secret in the code it lists the files; if it rejects the manifest it prints the same listing as `validate`. `share` creates a link and prints its token once; it cannot be read again, only revoked.

### Stacks

```sh
vertra stack list [--workspace <id>]
vertra stack get <id>
vertra stack update <id> [--check] [--set <question>=<value>] [--ram <service>=<MB>] [--yes] [--no-wait]
vertra stack rename <id> [<name>] [--description <text>]
vertra stack delete <id> [--delete-all] [--blob keep|delete] [--yes]
```

`get` shows the members (applications, databases, Blob folders), their connections and the template the stack came from. `update` moves a stack that came from a template to its latest version: `--check` only shows what would change (new version, security fix, new questions, memory that rose, services added or removed); without it the CLI asks the new questions, asks for confirmation (`--yes` skips it) and follows the job. A stack snapshot is taken first. `rename` changes the name and/or the description (an empty `--description ""` removes it).

`delete` removes only the stack by default: the apps and databases stay as loose resources and Blob files are kept. `--delete-all` also deletes every member; `--blob delete` (only with `--delete-all`) also deletes the Blob files. It runs right away and is permanent: to keep a copy, create a snapshot of each member first with `vertra snapshot create`. Without `--yes` it asks you to type the stack name (with `--json` or without a terminal it fails with `CONFIRMATION_REQUIRED`).

### Blob Storage

```bash
vertra blob ls photos/                       # files and folders under a prefix
vertra blob put ./logo.png images/logo.png   # private by default; --public for a public URL
vertra blob put ./logo.png --rename          # if the name is taken, saves as logo-1.png, logo-2.png, ...
vertra blob get images/logo.png ./logo.png   # downloads through a temporary link; never overwrites
vertra blob link 1234567890 --expires 600    # temporary download link (60 to 86400 seconds)
vertra blob rm 1234567890 --yes              # delete by ID
vertra blob stats                            # usage against the plan quota
```

`get` accepts an object ID or the exact path. Large files are sent in parts automatically.

### Releases and rollback

```bash
vertra app releases [<id>] [--page N] [--limit N]   # versions, newest first, and which ones can be restored
vertra app releases log [<id>] <release-id>         # log of a deploy that failed
vertra app rollback [<id>] <release-id> [--env]     # go back to that version and restart
```

`rollback` is available on every plan. It shows what will happen and asks before it runs; pass `--yes` in automation. With `--env` it also restores the environment variables saved with that version: it lists only their names and whether each one would be added, modified or removed, never the values, and needs an API key with the `apps:envs` scope. Without `--env` your current variables stay as they are.

### Region moves

Moving an application or database to another region is done from the dashboard. The CLI reads the moves:

```bash
vertra app moves [<id>] [--limit N]         # most recent first (1 to 20, default 5): regions, status, phase, progress
vertra app moves show [<id>] <move-id>      # one move, with the reason when it did not finish and the result when it did
vertra db moves [<id>] [--limit N]
vertra db moves show [<id>] <move-id>
```

While a move is queued or running, `vertra app status` and `vertra db status` show the resource as moving and `--json` carries `move_job_id` (the `<move-id>` to follow). The `reason` of a move that was rolled back or failed is shown as a short text.

### Deploy behavior

```bash
vertra app config [<id>] --zero-downtime auto|on|off   # on: depends on the plan
vertra app config [<id>] --auto-rollback on|off        # depends on the plan
vertra app config [<id>] --health-path /healthz        # or --clear-health-path
vertra app config [<id>] --auto-restart on|off         # restart the app when it crashes
```

The health path must start with `/`, use visible characters without spaces and have at most 200 characters. `vertra app info` shows the current values.

### Database credentials

`vertra db create` shows the database password once, in the answer of the create call; store it right away. Any other command shows it as `[redacted]`. To get a new password, run `vertra db credentials reset password <id> --yes`.

`vertra db credentials reset certificate <id> --yes` resets the certificates of a database. A database marked `legacy_host` still uses its previous address, and moving it to the current address is done only from the dashboard: for it the command does not call the API and prints the link to the database in the dashboard (the API answers 403 `WEBSITE_ONLY` to an API key).

`vertra app file delete` reports `space_released`: `now`, or `on_restart` when the app still has the file open and the disk space comes back when it restarts.

### Custom domains

```bash
vertra app domains list [<app-id>]
vertra app domains add example.com [--app <id>] [--port 3000] [--path-prefix /api] [--no-www]
vertra app domains add old.com --redirect-to example.com --redirect-status 301
vertra app domains update <domain-id|hostname> [--app <id>] [--port 8080] [--path-prefix /v1] [--redirect-to <domain>] [--redirect-status 308] [--primary]
vertra app domains dns <domain-id|hostname> [--app <id>]   # records to create at your DNS provider
vertra app domains remove <domain-id|hostname> [--app <id>] [--yes]
```

Every command takes the domain id or its hostname. `add` also creates the automatic `www`/root companion unless you pass `--no-www`; it does not count toward the plan limit. `--port` is 1 to 65535, `--redirect-status` is 301, 302, 307 or 308 (default 308), and `--path-prefix` is a literal path such as `/api`. In `update`, an empty `--path-prefix ""` or `--redirect-to ""` clears the value, and `--primary` swaps the domain with its companion as the main one. `remove` asks for confirmation and also removes the companion, unless the domain you remove is itself the companion. `app list --filter domain=shop` matches any domain of the app.

Run `vertra --help` or `vertra <command> --help` for every flag. When an ID is omitted, the CLI uses the linked application or lets you pick one. Destructive commands, plus `app stop`, `db stop` and `app env remove`, ask for confirmation; pass `--yes` in automation. Declining the prompt exits with status 1 and the message "Operation cancelled." (with `--json`, an error with code `CANCELLED` on stderr); it is never reported as success.

`app delete`, `db delete`, `db reset` and `snapshot restore` run right away and are permanent: the data is gone (or replaced) as soon as the command finishes. To keep a copy, create a snapshot first with `vertra snapshot create <resource-id> [--db]`. In a terminal, `db delete`, `db reset` and `snapshot restore` ask for confirmation instead of requiring `--yes`.

A restore runs as a job: `vertra snapshot restore <resource-id> <snapshot-id>` follows the job until it ends (a failed or skipped job exits with an error and its reason). Add `--no-wait` to return right away with the `job_id` (the data is not back yet) and follow it later with `vertra snapshot job <resource-id> <job-id> [--db] [--wait]` (`vertra snapshot jobs <resource-id> [--db] [--kind restore]` lists the jobs of a resource). Creating a database from a snapshot (`vertra db create --snapshot ...`) shows its `restore_job_id`; if that restore fails the database stays created, empty. `vertra app download` takes a manual snapshot of the app (it counts in the snapshot quota and shows in `vertra snapshot list`), follows its job and downloads the snapshot zip, so the API key needs the `snapshots:write` and `snapshots:read` scopes (the zip itself has no total deadline: a big one keeps coming while bytes arrive, and it fails only after 60 s without a byte; it is written to disk as it arrives, so a snapshot of several GB does not fill memory, and a failed or interrupted download leaves no partial file, nor touches an existing one); `vertra snapshot create` follows the job when the snapshot takes longer than the API waits. While a job runs, in a terminal, one line updates with its phase, percentage, bytes and the estimated time left (nothing is printed off a terminal, so `--json` output stays clean). For an app or database that lives in a workspace, pass `--workspace <id>` to `app download` and to `snapshot list`, `create`, `download`, `job`, `jobs` and `restore` (with it, `app download` and `snapshot create` need the resource id). These waits (`app download`, `snapshot create`, `snapshot restore`, `snapshot job --wait`) give up after 30 minutes; `--timeout <duration>` (for example `--timeout 2h`) changes it and `--timeout 0` removes the limit. When it runs out the job keeps going on the server and the CLI prints the command that follows it (`vertra snapshot job ... --wait`).

## Scripting

```bash
VERTRA_API_KEY=*** vertra deploy --json
```

With `--json`, output is the API response and errors keep the API's `code`, so scripts can branch on them. Colors are only used in a real terminal and respect `NO_COLOR`. `VERTRA_LANG` sets the language for a single run.

For GitHub Actions, see [vertracloud/github-action](https://github.com/vertracloud/github-action).

## Building from source

Requires Go 1.22+.

```bash
make build                   # ./bin/vertra
make test                    # go vet + go test
make dist VERSION=v0.2.0     # release archives for every platform in ./dist
```

## License

[MIT](LICENSE)
