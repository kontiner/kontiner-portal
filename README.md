# Kontiner Portal

A web portal for one [Kontiner](https://github.com/savana-id/kontiner) cluster. The design and the build order are in [PLAN.md](PLAN.md).

**Status: phase 1.** One read-only page lists the Boxes. There is no sign-in yet, and the portal acts as a cluster operator, so it listens only on this computer.

## Run it

You need Go 1.26, Node.js 24, GNU Make, and an operator identity from `kt master user create`.

```sh
make build
bin/portal --server https://MASTER:PORT --credentials DIR   # ca.crt, client.crt, client.key
```

Then open http://127.0.0.1:8080. `PORTAL_SERVER` and `PORTAL_CREDENTIALS` can replace the flags.

To try it without a real cluster, start Kontiner's simulated lab from a checkout of its repository:

```sh
make build && scripts/lab-sim.sh start /tmp/lab bin/kt   # credentials in /tmp/lab/ops
```

## Develop

```sh
make check              # format, vet, tests, type check
cd web && npm run dev   # live reload; /api goes to the portal on 127.0.0.1:8080
```
