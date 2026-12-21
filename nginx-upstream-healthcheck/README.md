# NGINX Upstream Healthcheck

This target builds the stable NGINX Open Source release as a static binary for glibc and musl with active HTTP and stream health checks, njs and VTS metrics.
The [native healthcheck module](ngx_http_upstream_healthcheck_module/ngx_http_upstream_healthcheck_module.c) runs probes against NGINX's selected peer.

This target owns its sources, operational configuration, account files, and optional examples independently of the nginx target.
It never consumes nginx build outputs or release packages.

## Build and packaged files

Build this target with `TAG=nginx-upstream-healthcheck-local go tool task snapshot -- nginx-upstream-healthcheck`.

Check the [manifest](../metadata.json) or run `go tool task manifest -- get-env nginx-upstream-healthcheck` for the NGINX, njs, QuickJS-NG and VTS versions.
The [Dockerfile](musl.Dockerfile) links the modules and QuickJS-NG statically without optional libxslt support.
The healthcheck module needs no extra runtime library.
The [glibc build](glibc.Dockerfile) also supports `auth_request` for access checks, `split_clients` for traffic allocation, `gunzip` for response decompression and `slice` for range caching.

Find the exported installation under `dist/nginx-upstream-healthcheck/`.
Release tags use the `nginx-upstream-healthcheck` prefix with the NGINX version.
The archive contains only `sbin/nginx`.

Use the [complete example](examples/config/nginx.conf) for HTTP, HTTPS, TLS-only, stream TCP and TLS probes and localhost metrics.
The example stays in the repository.
Set the resolver, backend names and listeners for your environment and supply the backend CA bundle.

## Start the image or release archive

The binary has a compiled prefix of `/home/nobody` and a default configuration path of `config/nginx.conf` beneath that prefix.
The scratch image places the installed files at `/` and starts `/sbin/nginx -p / -g 'daemon off;'`.
It includes the [operational configuration](config/nginx.conf), its HTTP include directory `config/conf.d`, runtime directories, and minimal `nobody` user and group records with ID 65534 for the workers.
The master starts as root and drops worker privileges to that account.
Mount your own configuration at `/config/nginx.conf` or HTTP snippets under `/config/conf.d`.
The base configuration retains the upstream default HTTP server and includes `conf.d/*.conf` within its HTTP context.
Keep `/logs` and any configured temporary directories writable.
The default image writes its PID to `/logs/nginx.pid` and logs beneath `/logs`.

For an archive deployment, supply the configuration, account records and runtime directories.
Extract the archive into a directory of your choice and pass an absolute prefix with `-p` to override `/home/nobody`.
Copy and adapt the repository healthcheck example as `<prefix>/config/nginx.conf` after replacing its resolver, backends, and listener addresses.
Its HTTP and stream sections form a complete top-level configuration, not an HTTP-only `config/conf.d` snippet.
Provide your backend CA at `<prefix>/config/backend-ca.pem`.
The example uses `backend-ca.pem` because NGINX resolves trusted certificate paths relative to the configuration directory.
Keep the checker and proxy trust directives pointed at the same bundle.

For a root master, supply a system `nobody` user and group or choose an existing worker account with the `user` directive.
Create writable `logs`, `client_body_temp`, and `proxy_temp` directories under the selected prefix before startup.

## njs scripting

Both NGINX targets include njs for HTTP and stream scripting.
The njs 1.0.2 release fixes XML security issues CVE-2026-101025 and CVE-2026-101019 and changes XML node-mutation compatibility and Fetch response validation.
Review the [official njs 1.0.2 release notes](https://nginx.org/en/docs/njs/changes.html#njs1.0.2) before upgrading existing scripts that use XML or Fetch.
Set `js_engine qjs;` in each context that imports an njs script.
The [official engine guidance](https://nginx.org/en/docs/njs/engine.html) recommends QuickJS for new configurations.

Use njs for application scripts and the native module for probes that require peer selection and direct socket access.

| Capability | njs support | Fit for these checks |
| --- | --- | --- |
| Periodic execution | [`js_periodic`](https://nginx.org/en/docs/http/ngx_http_js_module.html#js_periodic) and the [stream equivalent](https://nginx.org/en/docs/stream/ngx_stream_js_module.html#js_periodic) run handlers on a schedule. | Scheduling exists, but a handler cannot select NGINX's current resolved upstream peer. |
| Shared state | [njs shared dictionaries](https://nginx.org/en/docs/njs/reference.html) share values between workers. | Shared storage does not provide peer selection, asynchronous socket operations, or healthcheck lifecycle hooks. |
| HTTPS requests | [`ngx.fetch()`](https://nginx.org/en/docs/njs/reference.html#ngx_fetch) supports asynchronous HTTP requests with TLS verification controls in [HTTP](https://nginx.org/en/docs/http/ngx_http_js_module.html) and [stream](https://nginx.org/en/docs/stream/ngx_stream_js_module.html) contexts. | It can check an HTTPS URL, but it does not target the exact resolved peer selected by NGINX and it sends an HTTP request. |
| Arbitrary TCP and TLS-only probes | Stream njs supports session callbacks and HTTPS fetches. | It exposes no general outbound TCP client or TLS-only client that stops after certificate verification. |
| Resolved peer and routing APIs | NGINX exposes upstream peer storage to native modules. | njs has no API for the actual resolved peer address or the peer used by client routing. |
| Native module loading | [`js_load_http_native_module`](https://nginx.org/en/docs/http/ngx_http_js_module.html#js_load_http_native_module) and [`js_load_stream_native_module`](https://nginx.org/en/docs/stream/ngx_stream_js_module.html#js_load_stream_native_module) load native modules. | A custom C module would still be required to add peer and socket APIs, so this does not reduce maintenance. |

## HTTP health checks

Configure `healthcheck` inside each checked HTTP `upstream` block.
The upstream requires a shared `zone` and a built-in round-robin-compatible peer list.

Use the HTTP examples in [nginx.conf](examples/config/nginx.conf).

Replace the resolver, backend names, CA file, and listener addresses for your environment.
Healthcheck TLS settings and proxy TLS settings are independent.

> [!IMPORTANT]
>
> Keep certificate and hostname verification enabled for HTTPS backends.

| Type | Probe behavior |
| --- | --- |
| `http` | Sends an HTTP GET request and accepts a configured status code. |
| `https` | Verifies the TLS certificate and name, then sends the HTTP GET request. |
| `tls` | Verifies the TLS handshake, certificate, and name without sending HTTP data. |
| `tcp` | Succeeds when a connection to the selected peer succeeds. |

`https` and `tls` require both `healthcheck_tls_name` and `healthcheck_trusted_certificate`.
The TLS name supplies SNI and certificate hostname verification.
The TLS checks require a trusted CA and do not support disabling verification.
HTTP `type=tls` succeeds after a verified handshake and does not synthesize an HTTP response.
`healthcheck_statuses` lists accepted HTTP statuses and defaults to `200`.

| Parameter | Meaning |
| --- | --- |
| `type` | Selects `http`, `https`, `tls`, or `tcp` probe behavior. |
| `interval` | Sets the delay between checks using NGINX time syntax. |
| `timeout` | Bounds the complete connection, TLS, request, and response operation. |
| `fall` | Marks a peer unavailable after this many consecutive failed checks. |
| `rise` | Admits a new or recovering peer after this many successful checks. |
| `uri` | Sets the readiness request path for `http` and `https` checks. |
| `host` | Sets the HTTP `Host` header independently of the resolved peer address. |
| `concurrency` | Limits simultaneous probes within the upstream group. |
| `shm_size` | Sets the shared health state size for the upstream group. |

### Scheduling HTTP and stream probes

Both protocols use the same scheduling defaults.
For example, with the default five-second interval, three consecutive failures can take longer than 15 seconds to detect.
See `ngx_http_upstream_healthcheck_create_srv_conf` and `ngx_stream_upstream_healthcheck_create_srv_conf` in the [module source](ngx_http_upstream_healthcheck_module/ngx_http_upstream_healthcheck_module.c) for all defaults.
The [example](examples/config/nginx.conf) overrides timing for individual upstreams.

With `interval=N`, worker zero scans for due probes every N time units.
A probe that completes after its scheduling tick re-arms its next due time from completion time, plus N.
The next tick can arrive before that due time, so checks commonly run at up to about twice the configured interval even when probes finish before the next tick.
Long probes and concurrency limits can extend that delay.
Size failure detection and recovery windows for the observed cadence, probe duration, and `fall` or `rise` counts rather than assuming one result per N.

## Stream TCP and TLS checks

Configure `healthcheck_tcp` inside a checked `stream` `upstream` block with a shared `zone`.
The default `type=tcp` probe succeeds after connecting to the selected peer.

Use the stream examples in [nginx.conf](examples/config/nginx.conf).

For TLS-only stream checks, omit send and expect directives to stop after the verified handshake.
With payload and expectation directives, the probe continues over TLS and checks the application response.
TLS healthcheck settings are independent of stream `proxy_ssl` settings for client traffic.

`healthcheck_send` and `healthcheck_expect` configure one request and one expected byte sequence.
The `_hex` variants provide the same settings for binary protocols.
An expectation succeeds when its bytes appear in the response after the `min_recv` threshold is met.
The default response buffer is 4096 bytes, and `max_response` can change its size.
A connection failure, timeout, early close, unmet expectation, or full unmatched buffer fails the check.
A send without an expectation or `min_recv` confirms transport and write success only.

## DNS and peer lifecycle

Use NGINX's `resolve`, `zone`, and `resolver` directives for dynamic upstream names.
The checker walks NGINX's current peer lists, including resolved A and AAAA peers, backup peers, and SRV peers.
Each probe connects to the selected peer address that NGINX uses for client traffic.

New peers remain unavailable until they meet the configured recovery threshold.
Failure and recovery streaks belong to a peer instance instead of its position in the list.
Removed peers disappear from metrics, and results for removed instances are discarded.
Recreated peers start with fresh health state even when an address matches a removed peer.
An administratively configured `down` peer stays unavailable after successful checks.

Worker zero runs the probes and publishes health state for all workers through shared memory.
Worker replacement resumes checks, and a configuration reload creates fresh health state and resets counters.
New workers require the configured recovery threshold before admitting peers.
Graceful shutdown stops new probes and bounds active probes by their deadlines.

The checker requires NGINX's built-in round-robin-compatible peer storage.
Round robin, least connections, hash, random, and HTTP keepalive use this peer storage.
Third-party balancers with different peer storage are outside this target's supported profile.

## Metrics

`healthcheck_metrics` exports Prometheus metrics for HTTP and stream upstream peers from one HTTP location.
The metric labels include the upstream, configured server, resolved peer address, and backup role.
Use a separate VTS endpoint when you also need traffic metrics.

Use the `nginx_healthcheck_` prefix for HTTP and `nginx_stream_healthcheck_` for stream.
For example, query `nginx_healthcheck_peer_up` or `nginx_stream_healthcheck_peer_up` to check routing eligibility.

| Question | What to inspect |
| --- | --- |
| Can this peer receive traffic? | Check `peer_up`, the administrative state and rise or fall streaks. |
| How did the last probe finish? | Read `check_status` and `check_result`, plus `check_code` for HTTP. |
| Is the peer unstable? | Compare completed checks, failures, transitions to down, duration, state age and last check time. |
| Is the scheduler falling behind? | Check the last scan, worker PID, active probes, concurrency limit, limited scans and memory failures. |

Treat `check_status` of `-1` as untested, `0` as failure and `1` as success.
The last completed result can differ from current routing eligibility.
Local resource failures or shutdown aborts can classify the peer as `SOCKERR` while retaining its previous completed boolean result.
The `check_result` metric families emit one series for each result name on every peer, with one current result set to `1` and all others set to `0`.
TLS-only checks report no HTTP response code because they do not send an HTTP request.
The transition counter records failures and resource failures that change a ready peer to down.
It does not count a successful recovery as another failure.

| Result | Meaning |
| --- | --- |
| `UNKNOWN` | No probe or local failure has classified the peer yet. |
| `SOCKERR` | The checker could not create or operate its local socket or event state. |
| `L4OK` | The TCP connection succeeded for a connect-only check. |
| `L4TOUT` | The TCP connection did not complete before its timeout. |
| `L4CON` | The TCP connection failed, including a refused connection. |
| `L6OK` | The TLS handshake, trusted certificate chain, and hostname verification succeeded. |
| `L6TOUT` | The TLS handshake did not complete before its timeout. |
| `L6RSP` | The TLS handshake or certificate/name verification failed. |
| `L7OK` | The HTTP status was accepted, the stream response requirement was met, or a send-only payload was written. |
| `L7TOUT` | The HTTP or stream application exchange did not complete before its timeout. |
| `L7RSP` | The HTTP response was malformed or missing, or a stream response ended without a match. |
| `L7STS` | The HTTP response was valid but its status was not configured as accepted. |

## HAProxy behavior comparison

This repository tracks the HAProxy 3.4 series.
The result names follow layer distinctions documented by the [HAProxy 3.4 configuration manual](https://docs.haproxy.org/3.4/configuration.html).
The NGINX results classify the point where each probe succeeded or failed while retaining NGINX's selected-peer routing.

| Area | This target | HAProxy 3.4 behavior |
| --- | --- | --- |
| L4 and L6 | `L4OK`, `L4TOUT`, `L4CON`, `L6OK`, `L6TOUT`, and `L6RSP` distinguish connect and verified TLS outcomes. | HAProxy's [`tcp-check expect`](https://docs.haproxy.org/3.4/configuration.html#tcp-check%20expect) exposes corresponding L4 and L6 status classes. |
| L7 | `L7OK`, `L7TOUT`, `L7RSP`, and `L7STS` distinguish application success, timeout, response failure, and rejected HTTP status. | HAProxy exposes L7 check statuses and configurable status, body, and header expectations. |
| Peer routing | Checks each peer from NGINX's current upstream peer list. | HAProxy supports explicit check addresses, ports, connection steps, and [`check-ssl`](https://docs.haproxy.org/3.4/configuration.html#check-ssl) options. |
| TLS verification | Requires a trusted CA and hostname for TLS and HTTPS checks. | HAProxy exposes certificate verification, hostname checks, and separate SNI controls. |
| TCP exchange | Supports one send payload, one expected byte sequence, and a minimum receive length. | HAProxy supports multiple TCP check steps and protocol-specific check rules. |
| Scope | Supports active HTTP, HTTPS, TCP, TLS-only, and bounded stream send/expect checks. | This target does not claim complete HAProxy healthcheck parity. |

## Build and contributor checks

After the [snapshot build](#build-and-packaged-files), check the verification logs.
Both verification stages in the [Dockerfile](musl.Dockerfile) check executable permissions, ELF format, and static linking.
The CentOS stage also checks that the ELF type is `EXEC` or `DYN`.
Both stages run [`nginx -V`](https://nginx.org/en/docs/switches.html) under `strace` to confirm the binary starts and reports its version, compiler, and configure parameters.

Run `pnpm check` from the repository root as described in [Contributor checks](../.github/CONTRIBUTING.md#contributor-checks).
These checks do not establish runtime healthcheck acceptance.
