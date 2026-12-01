POTATOTEST++ is the project's local qualification toolkit. It measures actual behavior under controlled resource limits and checks content, privacy, recovery and regressions.

## Local checks

```bash
make check
make build
python3 -B scripts/security-smoke.py
python3 -B potatotest/proxy_hardened.py --binary bin/site
```

The hardened generic ingress fixture tests credential-header nominations, malformed queries and zero upstream transport activity for deliberate rejections.

## Interpreting results

Throughput depends on hardware, workload, concurrency, protocol, resource limits and cache state. Short synthetic benchmarks are not production capacity estimates. Actual production ingress, CDN shared caching, public certificate renewal and endurance qualification are separate gates.

Back to the [introduction](introduction).
