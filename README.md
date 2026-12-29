# Kontiner Portal

A web portal for one [Kontiner](https://github.com/savana-id/kontiner) cluster. The design and the build order are in [PLAN.md](PLAN.md).

**Status: phase 6 of 8, in progress.** Users sign in and see the Boxes that they may see and what each uses, now and in the past 15 days, with its workloads, their instances, the CPU and RAM that they use, CronJobs, Services, Ingresses, volumes with the space that they use, the names of Configs and Secrets and their keys, never the values of a Secret, the recent logs of an instance, and the revision history of a Box, which they can filter and where they can compare any two revisions. Users who may see every Box also see the nodes and what each uses, now and in the past 15 days. Everyone sees the names of the environment variables of a workload; operators and admins can also show each value, which the activity log records without the value. Operators and admins can apply a manifest after a preview of what it changes, show, change, and delete Configs, and change the image, the environment, the replicas, and the CPU, RAM, and process limits of a workload, restart it, delete one of its instances so that Kontiner replaces it, and roll a Box back to an earlier revision, except where a plugin manages it. A restart from here is a Change in the Box's history, which says that the workload restarted: Kontiner can tie a change to the revision that the user saw, but not yet a Restart. Admins can delete a Box, after typing its name and giving their password again; its volumes stay. Admins can run one command in an instance, or open a terminal there, after giving their password again; the activity log records the program and how it ended, not its arguments, input, or output. Admins manage users and read the activity log, which holds the result of each change. The portal listens only on this computer for now: serving others needs HTTPS and the list of allowed addresses, which come with the installer in phase 8.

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

## Run it in a Box

This deploys [box.yaml](box.yaml) to your own cluster without a registry. You also need Docker, `kt` with an operator identity, and root on a worker and on the master. Only `kt port-forward` reaches the portal: it has no HTTPS yet, so do not add a Service or an Ingress.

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

## Develop

```sh
make check              # format, vet, tests, type check
cd web && npm run dev   # live reload; /api goes to the portal on 127.0.0.1:8080
```
