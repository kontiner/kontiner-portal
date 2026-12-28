# Kontiner Portal

A web portal for one [Kontiner](https://github.com/savana-id/kontiner) cluster. The design and the build order are in [PLAN.md](PLAN.md).

**Status: phase 5 of 8, in progress.** Users sign in and see the Boxes that they may see and what each uses, now and in the past 15 days, with its workloads, their instances, the CPU and RAM that they use, CronJobs, Services, Ingresses, and volumes with the space that they use, the recent logs of an instance, and the revision history of a Box, which they can filter and where they can compare any two revisions. Users who may see every Box also see the nodes and what each uses, now and in the past 15 days. Operators and admins can change the image, the replicas, and the CPU, RAM, and process limits of a workload, restart it, delete one of its instances so that Kontiner replaces it, and roll a Box back to an earlier revision, except where a plugin manages it. A restart from here is a Change in the Box's history, which says that the workload restarted: Kontiner can tie a change to the revision that the user saw, but not yet a Restart. Admins manage users and read the activity log, which holds the result of each change. The portal listens only on this computer for now: serving others needs HTTPS and the list of allowed addresses, which come with the installer in phase 8.

## Run it

You need Go 1.26, Node.js 24, GNU Make, and an operator identity from `kt master user create`.

```sh
make build
bin/portal --server https://MASTER:PORT --credentials DIR --data DATA
```

`DIR` holds `ca.crt`, `client.crt`, and `client.key`. `DATA` holds the portal's database and signing key, and is created when it is missing.

Then open http://127.0.0.1:8080 and sign in as `admin`. The first password is in `DATA/first-admin-password`; the portal asks for a new one and deletes the file. `PORTAL_SERVER`, `PORTAL_CREDENTIALS`, and `PORTAL_DATA` can replace the flags.

The charts of past usage need the Prometheus of `kt setup monitoring`: add `--prometheus URL` (or `PORTAL_PROMETHEUS`). `kt setup monitoring` does not open Prometheus to other Boxes or to the network by default, so you must make it reachable. Without it, or while it is down, everything else works, also current usage.

If the Portal runs in a Box, share Prometheus with that Box (Kontiner v0.1.52 or newer) and use `http://prometheus.monitoring:9090`:

```sh
kt setup monitoring --share-prometheus portal
```

Access is per Box, not per workload: **every workload in the Box can read the metrics of all Boxes**, because Prometheus has no login. So:

- Give the Portal a Box of its own, with nothing else in it, and create it before you share with it.
- Deploy to it with a separate identity that can deploy to that Box only: `kt master user create portal-deploy --role deployer --box portal --out DIR`. This is not the operator identity that the Portal itself uses.

The session cookies are marked `Secure`. Chrome accepts them from `http://127.0.0.1`; other browsers were not tried.

If the password is lost, this prints a new one and ends the user's sessions, also while the portal runs:

```sh
bin/portal --data DATA reset-password admin
```

To try it without a real cluster, start Kontiner's simulated lab from a checkout of its repository:

```sh
make build && scripts/lab-sim.sh start /tmp/lab bin/kt   # credentials in /tmp/lab/ops
```

## Develop

```sh
make check              # format, vet, tests, type check
cd web && npm run dev   # live reload; /api goes to the portal on 127.0.0.1:8080
```
