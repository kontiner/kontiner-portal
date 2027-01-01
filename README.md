<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/images/logo/stacked/white/kontiner-portal-stacked-white.svg">
    <img src="docs/images/logo/stacked/color/kontiner-portal-stacked-color.svg" alt="Kontiner Portal logo" width="200">
  </picture>
</p>

# Kontiner Portal

A web portal for one [Kontiner](https://github.com/savana-id/kontiner) cluster. The design and the build order are in [PLAN.md](PLAN.md).

**Status: phases 6 to 8 in progress. It has not been tried on a real cluster.** Users sign in and see the Boxes that they may see and what each uses, now and in the past 15 days, with its workloads, how they scale, their instances, the CPU and RAM that they use, the requests and limits that Kontiner recommends for them, CronJobs, Services, Ingresses, volumes with the space that they use, the names of Configs and Secrets and their keys, never the values of a Secret, the recent logs of an instance, and the last events of a Box, and its revision history, which they can filter and where they can compare any two revisions. The table of Boxes can be sorted by each column. Users who may see every Box also see the nodes and what each uses, now and in the past 15 days. Everyone sees the names of the environment variables of a workload; operators and admins can also show each value, which the activity log records without the value. Operators and admins can apply a manifest after a preview of what it changes, and write it as YAML or in forms beside it, starting from what a Box is now (which the activity log records, since it shows the values of its variables and files), show, change, and delete Configs, and change the image, the environment, the replicas, and the CPU, RAM, and process limits of a workload, restart it, delete one of its instances so that Kontiner replaces it, and roll a Box back to an earlier revision, except where a plugin manages it. A restart from here is a Change in the Box's history, which says that the workload restarted: Kontiner can tie a change to the revision that the user saw, but not yet a Restart. Admins can add a node: the portal shows the commands and a token for one join, which is valid for 15 minutes. Admins can migrate an instance with its volumes to another node, after seeing which nodes can take it and whether it will be down, and follow it until the new instance is ready. Admins can delete a Box, after typing its name and giving their password again; its volumes stay. Admins can run one command in an instance, or open a terminal there, after giving their password again; the activity log records the program and how it ended, not its arguments, input, or output. Admins manage users and read the activity log, which holds the result of each change. Admins are told 60 days before the portal's certificate expires, and get alerts about nodes, workloads, rollouts, and the certificate.

## Install on a cluster

This needs Kontiner v0.1.62 or newer. Run `kt setup traefik` first, then, as an operator:

```sh
kt setup portal --host portal.lab.example --allow-from 10.0.0.0/8
```

It prints the address and, on a terminal, the first password of `admin`. Kontiner's guide `docs/portal.md` covers upgrades, the certificate, backup, restore, and removal.

**Keep it on a private network or VPN.** The portal has no second factor, and its certificate is that of an operator. It answers only requests for `--host`, over HTTPS, from an `--allow-from` range. It takes the client's address from Traefik, which replaces what a client says about itself; an instance that could reach the portal past Traefik could give a false address, but would still have to sign in.

Without `kt setup`, the same is set with `--in-box --host HOST --allow-from RANGE`, or `PORTAL_HOST` and `PORTAL_ALLOW_FROM` (ranges with commas).

## Run it

You need Go 1.26, Node.js 24, GNU Make, and an operator identity from `kt master user create`. If `kt` already works on this computer, one command builds and starts the portal:

```sh
make dev
```

It uses the server and the identity of the current `kt` context, **so changes in the portal are made on that cluster**. Open http://127.0.0.1:8080 and sign in as `admin` with the password in `.dev/first-admin-password`. `PORT=9000` picks another port. Ctrl-C stops it; `.dev` keeps the users and the activity log.

To choose the server, the identity, and the directories yourself:

```sh
make build
bin/portal --server https://MASTER:PORT --credentials DIR --data DATA
```

`DIR` holds `ca.crt`, `client.crt`, and `client.key`. `DATA` holds the portal's database and signing key, and is created when it is missing.

Then open http://127.0.0.1:8080 and sign in as `admin`. The first password is in `DATA/first-admin-password`; the portal asks for a new one and deletes the file. `PORTAL_SERVER`, `PORTAL_CREDENTIALS`, and `PORTAL_DATA` can replace the flags.

The charts of past usage need the Prometheus of `kt setup monitoring`: add `--prometheus URL` (or `PORTAL_PROMETHEUS`; the flag wins). `kt setup monitoring` does not open Prometheus to other Boxes or to the network by default, so you must make it reachable. Without it, or while it is down, everything else works, also current usage.

If the Portal runs in a Box (`--in-box`), share Prometheus with that Box (Kontiner v0.1.52 or newer). The Portal looks for it at `http://prometheus.monitoring:9090` every 30 seconds, also when monitoring is installed later, so it needs no URL. `--prometheus ""` turns that off.

```sh
kt setup monitoring --share-prometheus portal
```

Access is per Box, not per workload: **every workload in the Box can read the metrics of all Boxes**, because Prometheus has no login. So:

- Give the Portal a Box of its own, with nothing else in it, and create it before you share with it.
- From the Kontiner release with `kt setup portal` on, only operators can change the Box `portal`. Before that, any deployer that is not limited to other Boxes can.

The session cookies are marked `Secure`. Chrome accepts them from `http://127.0.0.1`; other browsers were not tried.

If the password is lost, this prints a new one and ends the user's sessions, also while the portal runs:

```sh
bin/portal --data DATA reset-password admin
```

To try it without a real cluster, start Kontiner's simulated lab from a checkout of its repository:

```sh
make build && scripts/lab-sim.sh start /tmp/lab bin/kt   # credentials in /tmp/lab/ops
```

## Try it in a Box without a release

This deploys [box.yaml](box.yaml) to your own cluster without a registry. You also need Docker, `kt` with an operator identity, and root on a worker and on the master. Only `kt port-forward` reaches the portal, so do not add a Service or an Ingress: for those, use `kt setup portal`.

The targets use the current context of `kt`; check it with `kt context list`.

1. Build the image and import it on the worker that will run the portal.

   ```sh
   make import
   ```

   If the worker is another machine, run `make image`, copy `bin/portal.tar` there, run `sudo kt image import portal.tar` on it, and add the digest that it prints to step 4 as `DIGEST=sha256:...`.

2. Create the volume on that worker, so that the portal runs where its image is. `kt get nodes` lists the names.

   ```sh
   make volume WORKER=NAME
   ```

3. On the master, issue an operator identity for the portal. Store it as a Secret of the Box, then delete the files.

   ```sh
   sudo kt master user create portal --role operator --data-dir MASTER_DATA --out ./identity
   sudo chown -R "$USER" ./identity
   make secret IDENTITY=./identity
   rm -r ./identity
   ```

4. Deploy. The master's address must be one that the worker can reach and that the master's certificate names, not 127.0.0.1.

   ```sh
   make deploy MASTER=HOST:PORT
   ```

5. Get a password for `admin`, and open http://127.0.0.1:8080. `kt get instances --box portal` shows the ID.

   ```sh
   make password INSTANCE=ID
   make open                  # PORT=9000 for another local port
   ```

For a new version, repeat steps 1 and 4. The volume keeps the users and the activity log, also when the Box is deleted.

## Alerts

The Alerts page, for admins, shows the problems that go on now and sets the limits and where messages go:

| Problem | Starts | Ends |
|---|---|---|
| Node stopped reporting | no report for more than 5 minutes | it reports again, or was removed |
| Disk almost full | more than 85% full | 2 points below the limit, so 83% or less |
| Too few ready instances | fewer than wanted for 5 minutes in a row | all are ready, or the workload was removed |
| Memory almost full | an instance uses more than 90% of its memory limit | all instances use 85% of it or less |
| Rollout failed | the last change of a Box failed | a later change succeeds |
| Out of memory | an instance was killed for using too much memory | all instances are ready and 10 minutes passed without another kill; for a CronJob, its next run succeeded |
| Certificate expires | the portal's certificate expires within 60 days | it was renewed with `kt setup portal` |

What the portal cannot know never ends an alert: a silent node, a value that was not measured, or a master that is down. The memory of CronJob runs is not checked, as the master does not list their limits. Memory includes the file cache, as in the limit itself. A kill for running out of memory is known from the master, also when it has replaced the instance. **With a Kontiner master or worker that is too old for that, it can go unnoticed**: then only the log of the failed instance tells it, until it is replaced.

- One message when a problem starts and one when it ends, by email (SMTP) and to a webhook. Only problems that start after a channel is set up are sent to it.
- A message that cannot be delivered is tried again for a day, in order. If the connection breaks just as the receiver accepts a message, it can arrive twice, with the same `id` (webhook) or `Message-ID` (email).
- **Nothing is checked while the portal is down, and only the certificate while the master is.** No other alert starts in the first minute after either is back. Watch the portal from outside the cluster.
- The mail password and the webhook address are in the portal's database, readable for its owner only, and in its backups. The API does not return them.

The webhook gets a POST with JSON. `event` is `started`, `ended`, or `test`; `kind` is one of
`workload_ready`,
`workload_memory`,
`rollout_failed`,
`workload_oom`,
`node_silent`, `node_disk`, and `certificate`:

```json
{"id": "K3J...-started", "event": "started", "kind": "node_disk", "target": "worker-a", "detail": "The disk is 91.2% full; the limit is 85%.", "startedAt": "2026-12-29T08:00:00Z", "at": "2026-12-29T08:00:00Z"}
```

## Release

Each merge to `main` is tagged and released by itself, if it has something to release: a `feat:` commit raises the minor version, `fix:` or `perf:` the patch version, and a breaking change (`feat!:`) the major version, or the minor one before 1.0. Other commits alone, such as `docs:` or `ci:`, release nothing. A tag can also be pushed by hand, for example for a pre-release.

A tag `vX.Y.Z` builds the image for amd64 and arm64, and publishes it as `ghcr.io/savana-id/kontiner-portal:X.Y.Z` with its provenance. Then set the version in Kontiner's `internal/portal`, so that `kt setup portal` installs it.

## Develop

```sh
make check              # format, vet, tests, type check
cd web && npm run dev   # live reload; /api goes to the portal on 127.0.0.1:8080
```
