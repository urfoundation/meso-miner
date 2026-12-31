# Project Structure

A map of the meso-miner repository, grouped by what each part is for. You do not need any of this to run a node. It is here for people who want to read or change the code.

meso-miner is the production-oriented fork of the URnetwork provider. The Go module is still named `github.com/urnetwork/connect`, so import paths look like upstream. Go 1.27.5.


The `top_heatmap_*.go` files render the selectable proxy heatmaps. Aurora and Blocks keep the rendered cell-to-proxy mapping for popup inspection, including grouped cells.

## The three programs you actually run

| Program | Source | What it is |
|---|---|---|
| `provider` | `provider/` | The relay node. Logs in, connects your proxies, earns. |
| `urnet-tools` | `cmd/urnet-tools/` + `internal/urnettools/` | The operator tool: status, logs, update, proxies, tuning. Used on Linux, macOS, Windows and FreeBSD hosts. |
| `urnet-docker` | `cmd/urnet-docker/` | The same tool for Docker hosts. It runs on the host and reaches into your containers. |

`cmd/fake-provider/` is a stand-in provider used only by CI lifecycle tests. `connectctl/` is an upstream developer tool and is not used in production.

## Provider (`provider/`)

Everything the provider binary does that is not the shared network stack.

- Entry point and runtime: `main.go`, `startup_banner.go`, `control_socket.go`, `control_state.go`, `pending_overrides*.go` (settings queued while the provider is stopped), `cli_front.go`, `cli_degraded_duration.go` (command names, per-command help and short usage errors), `hotswap*.go`, `thrash_watchdog.go`, `mem_shed.go` (the memory shed cap), `liveness_watchdog.go`, `loop_supervisor.go`.
- Proxy handling: `proxy_url*.go` (URL sources), `proxy_reload.go` (hot reload), `proxy_identity_prune.go` (drops the records of removed proxies), `proxy_state.go`, `proxy_id.go`, `proxy_health_log.go`, `proxy_slow_retry.go`, `proxy_probe.go`, `proxy_benchmark.go`, `proxy_grade_*.go`, `proxy_trim*.go`, `proxy_udp_check.go`, `proxy_udp_egress.go`, `proxy_slot_udp.go` (what each proxy slot does with UDP and when it checks the proxy again), `proxy_ipv6_probe.go`, `proxy_ipv6_stage.go`, `proxy_ipv6_udp.go`, `proxy_dualstack.go`, `proxy_udp_sweep.go`, `proxy_udp_persist.go`, `proxy_udp_identity.go`, `socks5_udp.go`, `ssrf_guard.go`.
- Login and identity: `auth_rate_limiter.go`, `proxy_admission_gate.go`, `client_jwt_*.go`, `jwt_store_lock*.go`, `network_refresh.go`, `renewal_watcher.go`, `wallet_*.go`.
- Extender role: `extender_*.go` (activate and run the role, probe and announce it, keep the extender directory on disk, and remove temporary files that an interrupted save left behind).
- Transport choices: `family_transport.go` (dual-stack for the direct identity), `h3_*.go` (HTTP/3), `alt_url.go` (the host of the fallback carriers), `direct.go`.
- Bittensor and claim commands: `sn*.go` (`sn_wait.go` estimates the claim date), `head_status*.go` (the read-only `head-status` answer), `claim_*.go`, `bt_*.go`, `fleet*.go`, `fleet_init.go`, `storage_preparation_unix.go`, `hotkey_wallet.go` (including offline mainnet fleet storage preparation, local canonical fleet manifest generation, and epoch 8 late-binding reporting).
- Logging and diagnostics: `tlog.go`, `shmlog_*.go`, `important_log.go`, `audit_ring.go`, `node_snapshot*.go`, `metrics_*.go` (Prometheus), `metrics_persist.go` (the persisted counters behind them), `lifetime_metrics.go` (the saved lifetime totals), `client_identity_*.go` (the unique client counts, kept in memory), `incident_capture.go`, `cpuwindow/` (the CPU split by class behind the `cpu_window` control request), `extender_bytes_tally.go` (the bytes each extender port relayed over the provider's lifetime).

## Operator tool (`cmd/urnet-tools/`, `cmd/urnet-docker/`, `internal/`)

- `internal/urnettools/` holds the operator logic: the command tree (`cobra.go`), provider discovery (`discover*.go`), status summary model (`status_summary.go`, `status_model.go`, `status_brief.go`, `status_json.go`), top dashboard and heatmaps (`top_*.go`, `logo.go`, `transport_shares.go`, including the ten pages, Neon theme, logo, clipboard, keyboard mode and lingering banner). The Lanes page is `top_page_flow*.go`, Gauges is `top_page_panel.go`, Host is `top_page_system.go` with `top_host.go`, the extender block of the Bytes page is `top_page_bytes_extender.go`, and `top_sample_clock.go` dates the graph samples, extender events and gossip ring (`extender_events.go`, `gossip_ring.go`), which coldkey pays (`sn_payee.go`), stored and refused settings (`provider_state_read.go`, `pending_overrides_rejected.go`), update with checksum verification (`update.go`, `release.go`), extender setup and firewall planning (`extender_setup.go`, `extender_platform.go`, `extender_firewall.go`), start/stop/restart (`lifecycle*.go`, `*_windows_route.go`), uninstall safety (`uninstall_process_guard.go`, `uninstall_unix.go`), capability restoration (`update_extender.go`), proxy commands, session save/load, self-heal, logs and Docker support (`cli_docker.go`, `docker.go`).
- `internal/tui/` is the terminal drawing kit behind `urnet-tools top`.
- `internal/brand/` holds the terminal wordmark and icon artwork, with the depth and width rules that pick and render an asset. The logo switches live in `internal/urnettools/logo.go`.
- `internal/nicstat/` reads cumulative Linux network interface byte counters.
- `internal/verdictfeed/` reads the signed backend-health feed (off by default).
- `internal/promtext/`, `internal/durable*/` are small support packages for metrics checks and durable state.
- `internal/releasesignature/` checks the `SHA256SUMS` list and its signature for a release. `urnet-tools update` uses it. See `docs/RELEASE_SIGNATURES.md`.
- `portmap/` asks the home router to forward the extender's ports by PCP, NAT-PMP or UPnP IGD. The provider uses it from `provider/extender_portmap.go`.

## Network stack (repository root)

The Go files in the root directory are the shared engine. By prefix:

| Prefix | What it covers |
|---|---|
| `transfer*.go`, `p2p_source_controls.go` | Contracts, encryption (including `transfer_encrypt_cancellation.go` and post-quantum provide capability and client key registration in `transfer_key_registration.go`), P2P source policy controls, routing, queues, retries |
| `transport*.go`, `http_upgrade*.go`, `message_framer*.go` | Connections to the platform: WebSocket (H1), H1+, QUIC/H3, WebRTC, `Retry-After` and connection-cap backoff (`transport_retry_after.go`), pluggable tunnel |
| `net*.go`, `egress*.go`, `control_family*.go` | Dialing, DNS-over-HTTPS (including `net_http_doh_bootstrap.go` plain DNS fallback), resilient connections, dual-stack |
| `ip*.go` | IP packet relay, NAT, fragments, ICMP, UDP |
| `ip_security*.go` | Traffic policy, including the CFAA, DMCA and messaging rules, and the provider-local rule (`ip_security_local.go`, `ip_security_dial.go`, `ip_security_nat_dial.go`) |
| `proxy_*.go` (root) | Proxy scoring and target-family logic shared with the provider |
| `reconnect_*.go`, `transport_flap_guard.go` | Protection against reconnect storms |
| `message_pool*.go`, `memory_budget.go`, `sysmem_*.go`, `tuning.go`, `provider_share_limiter.go` | Memory use, auto-tuning and the optional pacing of provider returns |
| `jwt.go`, `api*.go` | Platform API client and tokens |
| `log_quiet.go`, `backend_health.go`, `provider/log_level.go` | The opt-in quiet log level and the backend health summary that replaces the hidden lines. |
| `log*.go`, `metrics_*.go`, `trace.go` | Logging and Prometheus metrics, including the scrape cache and per-proxy series limit |

Test files sit beside the code they test (`*_test.go`). A check that fails once and passes on a re-run is a flaky test. See [Known Flaky Tests](https://github.com/urfoundation/meso-miner/wiki/Known-Flaky-Tests) for the known ones and how to re-run one.

## Supporting code

- `protocol/`: protocol buffer definitions (`*.proto`) and generated Go. Do not edit the generated files; run `make` in that folder. `ed25519_public_key.go` holds the check that refuses small-order and non-canonical Ed25519 public keys.
- `api/`: platform API definitions.
- `extender/`: extender transport.
- `extenderrole/`, `gossip/`: extender serving core and its feed layer (see [Extender](https://github.com/urfoundation/meso-miner/wiki/Extender)).
- `fingerprint/`: ClientHello capture and diff tooling.
- `blocker/`: tool that builds the default block lists. `blocker/sign` signs a network update payload. `security/`: source list URLs for the IP blocklist.
- `hotkeywallet/`, `durablesys/`, `durablevolume/`: Bittensor wallet storage, claim tools and fleet storage durable-disk support. `durablevolume` also exposes `CheckOwnerLocalPreparation`, a read-only owner-local plan preflight check used before applying fleet storage.
- `emoji/`, `res/`: small assets.
- `fleetdevice/`: the provider's half of a Top 200 claim. It checks a fleet binding and signs it with the client key. `fleetdevice/fleetauth/` holds the hotkey authorization and signature checks.
- `third_party/`: vendored Go packages (Substrate RPC client, Windows named pipes, yamux). Licenses are in `THIRD_PARTY_LICENSES.md`.

## Install, packaging and deployment

- `scripts/`: installers and uninstallers (`Provider_Install_Linux.sh`, `_Mac.sh`, `_Win32.ps1`, `_FreeBSD.sh`, `_OpenBSD.sh`), the Docker host installer (`install-urnet-docker.sh`), logo generation (`generate_terminal_logo.py`) and release helpers (`pre-tag-check.sh`, `compute-meso-tag.sh`).
- `.github/scripts/`: the CI, installer, release and blocklist sync helpers. See [Blocklist Sync](https://github.com/urfoundation/meso-miner/wiki/Blocklist-Sync) for the sync helpers.
- `Dockerfile` and `docker/scripts/`: the container image. `entrypoint.sh` picks the start script from the `BUILD` setting.
- `pelican/`: egg for the Pelican game-server panel.
- `monitoring/`: ready-made Prometheus and Grafana stack. See [Monitoring](https://github.com/urfoundation/meso-miner/wiki/Monitoring).
- `.github/workflows/`: workflow definitions for builds, releases, scans, OpenBSD VM tests (`openbsd.yml`) and checks. GitHub Actions is enabled in this repository.

## Documentation

- [README.md](https://github.com/urfoundation/meso-miner/blob/main/README.md): start here.
- `docs/`: one page per topic. `docs/guides/` has beginner, intermediate and advanced walkthroughs. `docs/design/` is design history for maintainers.
- [CHANGELOG.md](https://github.com/urfoundation/meso-miner/blob/main/CHANGELOG.md) and `releases/`: what changed in each release. Release notes before the `v2026...` ones are inherited from the 3.23-fix line.
- [FORK_CHANGES.md](https://github.com/urfoundation/meso-miner/blob/main/FORK_CHANGES.md): everything this fork changed compared with upstream.
- [LOG_REFERENCE.md](https://github.com/urfoundation/meso-miner/blob/main/LOG_REFERENCE.md): what each log line means.
- [CODESTYLE.md](https://github.com/urfoundation/meso-miner/blob/main/CODESTYLE.md), [AI.md](https://github.com/urfoundation/meso-miner/blob/main/AI.md): conventions and a guide for AI assistants.

## What was removed

The Hub (fleet dashboard server) and its commands were removed in `v2026.10.22-1078651310-meso`. Fleet visibility now comes from Prometheus `/metrics` (`urnet-tools metrics on`) with the monitoring bundle and Grafana.
