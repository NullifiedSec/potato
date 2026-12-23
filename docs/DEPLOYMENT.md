# Deployment groundwork (not activated)

The engine is currently a local development fixture. These are example operational contracts, not authorization to deploy. No service installation, firewall changes, DNS, certificates, image push or production activation are performed by the build.

## Local release

Run make release on a trusted build machine with Go, Make, and standard Linux tools. Generation and tests precede a CGO-disabled, trimpath executable build. The release directory under .build/releases is named after the SHA-256 of the checksum manifest and contains checksums, toolchain/module settings, content digest, container config and Containerfile. Verify SHA256SUMS before use. This is integrity metadata, not a signed provenance attestation. Identical inputs/toolchain should produce identical output; qualification across different machines is pending. Build tools and dependencies are not needed at runtime.

## Native systemd and Caddy

The example service assumes a verified release at /opt/native-site/releases/<digest>/site and an operator-managed current symlink at /opt/native-site/current. The JSON configuration at /etc/native-site/config.json must be readable by the dynamic service user. Use deploy/native.json as a starting point. Bind only to loopback when proxying. The systemd unit uses a dynamic unprivileged user, no capabilities, read-only filesystem protections and restart-on-failure. The unit passed systemd-analyze verify with the local release executable path substituted; it has not been installed or started. Do not install or start it until explicitly approved.

The Caddy example requires an actual authorized DNS hostname and TLS configuration. Do not enable access logs or proxy compression/cache overrides without privacy tests. Caddy and its platform may still emit operational/error logs; validate redaction, retention, trusted proxies, TLS and the entire request path. The origin does not interpret forwarding headers. No CDN cache is enabled.

## Rootless Podman or Docker

From a verified release directory, example commands (not executed by make release):

    podman build --network none --pull=never -f Containerfile -t native-site:local .
    podman run --rm --read-only --cap-drop=all --security-opt=no-new-privileges -p 127.0.0.1:8080:8080 native-site:local

Docker accepts analogous build/run arguments. Use rootless mode when supported. The scratch image runs numeric nonroot UID/GID 65532 and contains only the static executable and config. The container binds internally to all interfaces but the example host publication is loopback-only. Health checks are external HTTP probes, since the image has no shell or curl. The local rootless Podman 6.2.0 scratch image passed smoke checks for readiness, liveness, status and strict article delivery with a read-only root filesystem, nonroot UID, dropped capabilities and a 128 PID limit. No image pull or push was performed. The existing small-fixture cgroup CPU/memory profiles were qualified separately in POTATOTEST++ (latest revision-001); Docker, production deployment and larger workloads remain unqualified.

## Activation and rollback contract

Build away from production, verify checksums and exact candidate, stage immutable releases, run a candidate on an isolated port, and check /healthz, /readyz and representative pages/privacy/publication gates before activation. Keep the previous verified release. Serialize activation with a lock, atomically change the current symlink, restart the service, verify readiness and smoke checks, and restore the previous symlink/restart if verification fails. Never remove the previous release before confirming recovery. This is an operator procedure, not an implemented activation script. A restart is not zero-downtime; a separate proxy handover strategy is required. No mutable database is configured. GitHub Actions workflow Engine qualification (`.github/workflows/ci.yml`) is active. Signed provenance, rollback drills, and production operational testing remain pending.


### Content-only live activation

The restart procedure above remains the default and applies to executable/legacy JSON changes. Opt-in Linux packed content supports SIGHUP after atomically editing the trusted config; see [publishing workflow](PUBLISHING.md#live-activation-linux-packed-content). The example systemd unit has no automatic ExecReload. Do not signal unrelated processes or use SIGHUP unless the running config enabled liveReload. No unit installation or production activation has been performed.

## Local candidate ingress qualification

The example Caddyfile now rejects credential-header nominations and invalid raw query syntax before proxy normalization. Local Caddy 2.11.7 and independent recorder checks passed; public TLS, HSTS, CDN and actual host configuration remain unqualified. See [launch gates](LAUNCH-GATES.md).
