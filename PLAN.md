# Kontiner Portal: plan

A web portal for one Kontiner cluster, used by our own team.

Design agreed on 2026-12-25. Facts about Kontiner were checked in its source on
the same day.

## Decisions

| Topic | Decision |
|---|---|
| Users | Our own team only, no outside tenants |
| Clusters | One per portal |
| Packaging | An optional, separate part of Kontiner, installed with `kt setup portal` |
| Location | A system Box in the cluster; `kt` is the fallback when the cluster is down |
| Network | Private network or VPN only. A firm requirement, because there is no MFA |
| Kontiner access | Through the SDK (`github.com/savana-id/kontiner/sdk`) with one operator certificate |
| Frontend | Svelte, Bits UI, Tailwind CSS; English only |
| Storage | SQLite on a named volume, so the portal runs as one replica |
| Sign-in | Own user management, username and password, JWT |
| Source of truth | Git/CI wins: the next manifest apply replaces changes made in the portal |
| Usage | CPU, RAM, and disk for every node, Box, workload, and instance, with 15 days of history |
| Release | Every feature below ships in one release |

### Won't do

- **MFA** (including Google Authenticator). A stolen password is therefore enough
  to sign in; the private network is the main protection.

### Stays in `kt`

- Deleting volumes: it destroys data, and the master's API has no call for it.
- Fencing and unfencing nodes: fencing a node that still runs can lead to two
  copies writing the same data.

## Architecture

The SDK is a Go package and the master only accepts mutual TLS, so the browser
cannot use either directly. A Go backend sits in between:

```
Browser --HTTPS--> Traefik --> Portal server (Go + SDK) --mTLS--> Kontiner master
                                      |
                                      +--> Prometheus (usage history)
```

- **Portal server.** Holds the client certificate, calls the SDK, and exposes a
  JSON API under `/api`. The certificate and key never reach the browser.
- **Frontend.** SvelteKit with TypeScript, built as a static single-page app and
  embedded in the Go binary.
- **Address.** An Ingress on a host name chosen at install, with a certificate we
  provide. Until then Kontiner's self-signed one is used.
- **Private access.** A private host name is not enough when the same Traefik
  also serves public sites. The portal also refuses clients outside a
  configured list of address ranges.
- **Operator certificate.** Stored as a Kontiner Secret and valid for at most one
  year. `kt setup portal` creates it, and running the command again renews it.
  The portal warns 60 days before it expires.

```
cmd/portal/       entry point and admin commands
internal/api/     JSON handlers over the SDK
internal/auth/    users, passwords, JWTs, roles
internal/usage/   current usage and Prometheus history
internal/alerts/  rules and delivery
internal/audit/   activity log
web/              the SvelteKit app
```

## Installing: `kt setup portal`

The portal is optional. A cluster without it works exactly as before, and the
portal keeps its own repository, image, and version. The command works like
`kt setup monitoring` and `kt setup traefik`:

```sh
kt setup portal --host portal.lab.example --allow-from 10.0.0.0/8
```

| Flag | Meaning |
|---|---|
| `--host` | Host name of the portal's Ingress. Required on the first install |
| `--allow-from` | Address range that may connect; repeatable. Required on the first install |
| `--tls-ref` | Secret with `tls.crt` and `tls.key`; self-signed while it is missing |
| `--master-url` | API address that instances can reach, as for monitoring |
| `--volume` | Volume with the users and the activity log, for example a restored one |
| `--image` | Another image than the pinned release |
| `--print` | Print the manifest and change nothing |

- **What it does.** Creates the operator certificate and stores it as a Secret,
  creates the volume, applies the `portal` Box, and waits until it is ready. It
  then prints the address, the `admin` user, and, on a terminal, the first
  password. Elsewhere it prints the command that reads it, to keep it out of logs.
- **Safe to run again.** Settings, users, and the certificate are kept, and
  nothing restarts when nothing changed. It replaces a certificate that expires
  within 60 days, and upgrades the portal to the version that this `kt` release
  pins.
- **Traefik is required.** The command stops with a clear message if
  `kt setup traefik` has not been run.
- **Monitoring is optional.** Without `kt setup monitoring`, everything works
  except usage history, whose place says how to turn it on: an operator shares
  Prometheus with the portal by name, which this command never does by itself. The two commands can
  be run in either order.
- **Removing it.** `kt delete box portal` removes the portal and keeps its volume.
  The certificate is then revoked with `kt master user revoke`.

## Kontiner changes needed first

Each is made and released before the portal page that needs it. This is the
biggest schedule risk.

1. **Instance usage.** CPU, RAM, and report time in the instance API and SDK.
   Workers already report them, but only `/metrics` exposes them.
2. **Requests and limits** in the SDK's `Workload`.
3. **Node usage.** Workers report host CPU and RAM usage and total disk. Today
   there is only allocatable, allocated, and free disk.
4. **Disk per instance and volume.** Not measured today.
5. **Metrics.** Export the new node and disk usage on the master's `/metrics`.
6. **Prometheus access.** An option in `kt setup monitoring` to share the
   `prometheus` Service with the portal's Box.
7. **Revisions.** API and SDK calls to list a Box's revisions (number, time,
   caller, operation, result, in pages) and to read one.
8. **SDK calls** for what only the API has: exec (one command, and interactive),
   list, read, and delete Configs, create a volume, and cordon, uncordon, and
   drain a node.
9. **System Box.** Treat the portal's Box like `monitoring`, so only operator
    identities can read or change it.
10. **`kt setup portal`.** The command above, and an operator-only API call that
    issues the portal's certificate under its own name, so it can be revoked
    alone. `kt setup NAME` treats unknown names as plugins today, so `portal`
    becomes a reserved name.

## Users and permissions

| | viewer | operator | admin |
|---|---|---|---|
| View Boxes, workloads, usage, logs, revision history | yes | yes | yes |
| Environment and Config values | hidden | on click | on click |
| Change workloads, roll back, apply manifests | no | yes | yes |
| List Configs and Secrets with their key names | yes | yes | yes |
| Edit Configs | no | yes | yes |
| View nodes | unless limited to Boxes | unless limited to Boxes | yes |
| Cordon, uncordon, drain; create volumes | no | no | yes |
| Exec and terminal on an instance; delete a Box; change the portal's own Box | no | no | yes |
| Users, alerts, activity log | no | no | yes |

- `operator` and `viewer` can be limited to chosen Boxes.
- The master sees every portal user as the same operator, so the portal checks
  the role and Box on every `/api` route.
- Hidden values are removed by the server, including in revision history and
  manifests, not only in the page.
- Admins create, disable, and delete users, reset passwords, and set roles and
  Boxes. The last active admin cannot be removed.

### Sign-in

- **Default user.** When there are no users, the portal creates `admin` with a
  random password and writes it to a file on its volume. `kt setup portal` reads
  it and prints it on a terminal; `kt exec` can read it too. The log shows only the file's path,
  because logs are shipped to Loki. The
  first sign-in must change the password, which deletes the file.
- **Passwords.** At least 12 characters, common ones rejected, hashed with
  Argon2id. Failed attempts add a growing delay per user and address, with no
  hard lockout. A command on the server resets a lost admin password.
- **Tokens.** A 15-minute access JWT and a 7-day refresh token in `HttpOnly`,
  `Secure`, `SameSite=Strict` cookies. Refresh tokens are stored hashed and
  replaced on each use. The signing key is kept on the volume.
- **Revoking.** Disabling a user, changing their role, or resetting their password
  ends their sessions at once; the server checks the user on every request.
- **Password again.** Required to delete a Box, drain a node, run a command, or
  open a terminal. Deleting a Box also requires typing its name.

### Activity log

Sign-ins, user changes, and every action, with user, time, target, and result.
For a limit change it holds the old and new values, never Secret values. Kept for
one year and visible only to `admin`.

## Features

### Resource usage

| Level | CPU and RAM | Disk | Shown against |
|---|---|---|---|
| Instance | Its own | All its files, including its copy of the image, plus logs | Its request and limit |
| Workload | Sum of its instances | Its instances plus the volumes it mounts | Requests and limits x replicas |
| Box | Sum of its workloads | Its instances plus its volumes, each counted once | Sum of its workloads |
| Node | Whole host, plus the share used by instances | Used and free on the Kontiner data filesystem | Capacity, allocatable, and allocated |

- Shown on every list row and detail page. The server does the sums.
- CPU and RAM update every few seconds. Disk below the node is scanned every 5
  minutes at low priority; a very large volume may take longer.
- Instance disk is labelled "includes image", because Kontiner copies the image's
  files for each instance.
- Missing or stale data shows as "unknown" with its last report time, never as
  zero. A total with missing parts is marked as partial.
- **History.** Ranges of 1 hour, 6 hours, 24 hours, and 7 days, plus a custom
  range up to 15 days, from Prometheus (needs `kt setup monitoring`). The
  server builds each query and limits it to the user's Boxes.
- Current usage comes from the master, so it works without Prometheus.

### Revision history

- A "History" tab on the Box page, newest first, 50 per page. Kontiner versions
  the whole Box, so a workload page shows the revisions that changed it.
- **Columns.** Revision, date and time, who, how (apply, change, restart, rollback,
  autoscaler), what changed, and the rollout's result. The current and last
  successful revisions are marked.
- **Date and time.** In the viewer's time zone, for example
  `2026-12-25 14:03:27 (UTC+7)`, with the relative time beside it. The whole
  portal uses this format.
- **Who.** The portal stores its user with the operation ID of each change.
  Changes from `kt` or CI show the certificate's name.
- **Compare** any two revisions. **Roll back** to any earlier one, which creates a
  new revision. Config contents are not rolled back, and the dialog says so.
- Autoscaler revisions are hidden by default. Filters: date, user, result.

### Workload actions

- Scale, set limits, change the image and environment, restart, delete an
  instance, roll back, and apply a manifest. Each follows its operation to the
  end and offers a rollback if it fails.
- Edits send `IfRevision` and show a conflict when the Box has changed meanwhile.
- After an edit, the portal shows the YAML to copy into the manifest, because the
  next apply from Git replaces it.
- Workloads managed by a plugin are read only, because the master refuses changes.

**Limits form**

- CPU and RAM request and limit, and the process limit, per replica, with the
  total for all replicas. Current usage and the 7-day peak are shown beside them.
- The request reserves capacity; the limit is the most an instance may use. No
  CPU limit means uncapped. No RAM limit means the RAM request is the cap.
- It warns when: the RAM limit is below current usage, no node has room for the
  new size, the workload has volumes and will have downtime, or it autoscales
  (scaling is measured against the CPU request).
- What Kontiner recommends can be filled in with one button. It is shown on the
  page of the workload too, once the master has measured for a day.
- No disk limit: Kontiner cannot enforce one.

### Secrets and Configs

- Each Box page lists its Configs and its Secrets, with their key names, when
  they last changed, and the workloads that use them.
- **Configs** can be read and edited: add, change, or remove a key.
- **Secrets** show only their key names. The portal never shows, changes, or
  deletes a value; use `kt secret set`. The server never sends values to the page.
- A Config synced from Vault is read only.
- The form lists the workloads that saving a Config will restart.

### Nodes and volumes

- Cordon, uncordon, and drain. Before a drain, the portal lists what will move,
  what cannot, and which workloads will have downtime.
- Create a volume on a chosen node.

### Instance IP

- The instance lists and the instance page show each instance's internal IP, with
  a button to copy it. The SDK already has it (`Instance.IP`).
- It shows "unknown" until the worker reports it, and it changes when the
  instance is replaced.
- The page says that only the same Box can connect to this IP, unless a Service
  is shared, so nobody expects to open it in a browser.

### Exec on an instance

The instance page has two ways to run something inside it, like `kt exec`. Both
are for `admin` only and ask for the password again, because a command can read
the instance's Secrets and environment. The agents of plugins are left out.

- **One command.** Shows its output, error output, and exit code when it ends. It
  gets no input, and it stops after 30 seconds unless the user allows more, up to
  10 minutes. Kontiner returns at most 320 KiB of each output. The activity log
  records who, the instance, the program's name, and the exit code, not the
  arguments or the output, because they can hold a password.
- **Terminal.** An interactive shell. Kontiner ends a session after 30 idle
  minutes and allows 64 at once. The browser connects by WebSocket; the server
  checks its origin. The activity log records who, where, and how long, not what
  was typed.
- An image without a shell, such as the portal's own, can still run one command.

### Alerts

The portal checks fixed rules itself, with limits that `admin` can change:

- A node stops reporting for 5 minutes, or its disk is over 85% full.
- A workload has too few ready instances for 5 minutes.
- An instance's RAM is over 90% of its limit, or it was killed for running out of
  memory.
- A rollout fails.
- The operator certificate expires within 60 days.

Delivery is by email (our own mail server) and a generic webhook: one message when
a problem starts and one when it ends. No alerts go out while the portal is down,
so an outside uptime check watches the portal.

## Build order

Kontiner changes start alongside phase 1. Each phase is tried on a test cluster
when it is finished, although nothing ships until all are done. Until phase 2 is
done, the portal listens on localhost only and reaches Prometheus through
`kt port-forward`.

1. **Foundation.** Go server, SvelteKit app, and one page end to end: the Boxes.
2. **Sign-in, roles, and activity log.** Every later route is built with its
   permission check and test.
3. **Views.** Boxes, workloads, instances, CronJobs, Services, Ingresses, volumes,
   nodes, logs, and revision history.
4. **Usage.** Current CPU, RAM, and disk at every level, then history.
5. **Actions.** Workload actions, limits, rollback, manifests, deleting a Box,
   editing Configs, and the list of Secrets with their key names.
6. **Node actions, volumes, and exec on an instance.**
7. **Alerts.**
8. **Setup and release.** Image, CI, `kt setup portal`, `kt backup` for the
   portal's volume, and an install and restore guide.

## Done when

On a real cluster with at least two workers:

- Usage at every level matches what the servers report, within 5% for CPU and RAM.
- Automated tests check every API route against every role, including Box limits.
- Changing a limit, rolling back, and handling a failed rollout work from the
  browser.
- `kt setup portal` installs, re-runs without a restart, upgrades, and renews the
  certificate, with and without monitoring installed.
- The portal recovers from a restart, a Prometheus outage, and a restore from
  backup.

## Known limits

- **One replica.** Updating the portal takes it offline briefly.
- **Logs do not stream.** The server polls `Logs` with a short `Since` and drops
  lines already shown. Older history is in Loki.
- **A stolen `admin` password gives control of the whole cluster.**
