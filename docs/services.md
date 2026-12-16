# Service Fixtures

<!-- cspell:words RABBITSTREAM rediss tmpfs -->

The gate runner owns generic PostgreSQL, Valkey, TLS Valkey, Redis, NATS, NSQ,
RabbitMQ, RabbitMQ Streams, and OpenSearch fixtures used by current libraries.

Every lease uses unique task-owned containers, networks, volumes, ports,
credentials, and files. Readiness is bounded and deterministic. Environment is
exposed only to the selected module gate, and cleanup removes only exact owned
resources on success or failure.

Generic container-start failures retain Docker's diagnostic stderr tail,
bounded to 4 KiB including a truncation marker. Known fixture credentials are
redacted and terminal control text is normalized; stdout remains discarded.
Empty stderr preserves the original failure. This diagnostic does not change
readiness, cleanup, or required-gate acceptance.

Fixtures are intentionally not exposed as detached `services start` and
`services stop` commands. `golib check` starts the selected module's declared
fixtures in-process, passes their environment only to that gate, and closes the
lease on success, failure, or process cancellation. This prevents stale state
files and orphaned manual leases from becoming another lifecycle protocol.

`golib services cycle [--module DIR]` exposes only the safe bounded lifecycle:
start, readiness, and immediate cleanup. It supports diagnostics and
reproducible lifecycle measurements without returning credentials, state files,
or a lease that another process must remember to close.

RabbitMQ Streams supports standalone, three-node cluster, rolling-upgrade,
authorization, Toxiproxy, and mutual-TLS scenarios. OpenSearch images come from
a strict module-owned digest lock. Package-specific schemas and payloads remain
in the consumer repository.

RabbitMQ Streams gates that recreate cluster members receive the generated
Compose path and project through `RABBITSTREAM_CLUSTER_COMPOSE` and
`RABBITSTREAM_CLUSTER_PROJECT`. The same gate environment exposes the exact
task-owned `RABBITSTREAM_NETWORK`, `RABBITSTREAM_VOLUME_RABBIT1`,
`RABBITSTREAM_VOLUME_RABBIT2`, `RABBITSTREAM_VOLUME_RABBIT3`,
`RABBITSTREAM_VOLUME_TLS_CERTS`, and `RABBITSTREAM_VOLUME_TLS_DATA` identities.
Consumers must pass those values back to the generated Compose file rather than
constructing names or using shared resources.

## TLS Valkey

The `valkey-tls` service starts a TLS-only Valkey primary and one replica on a
task-owned network. Both require the `default` user's generated password, and
the replica follows the primary over TLS. Each lease generates a one-day CA and
a server certificate that names only `localhost`, so a client that dials
`127.0.0.1` with server-name verification must fail. The primary enables
`DEBUG RESTART`, which restarts the server process in place and keeps its port.
The server saves its dataset during that graceful restart and loads it again.
Data lives on a tmpfs and disappears with the lease.

The gate environment exposes `VALKEY_TLS_ENDPOINT` and
`VALKEY_TLS_REPLICA_ENDPOINT` as `rediss://localhost:<port>` URLs,
`VALKEY_TLS_ADDRESS` and `VALKEY_TLS_REPLICA_ADDRESS` as `127.0.0.1:<port>`,
`VALKEY_TLS_SERVER_NAME`, and the paths `VALKEY_TLS_CA_FILE` and
`VALKEY_TLS_PASSWORD_FILE`. The files live in the task workspace; the password
never appears in container arguments or diagnostics.
