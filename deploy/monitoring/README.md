# Local pipeline monitoring

From the repository root, start the stack with the optional overlay.

```sh
docker compose -f compose.yaml -f compose.monitoring.yaml up -d --build
```

Open [Grafana](http://127.0.0.1:3000/d/railtrace-operations) or inspect the [Prometheus target](http://127.0.0.1:9091/targets). Set `RAILTRACE_GRAFANA_PORT` and `RAILTRACE_PROMETHEUS_PORT` to override the loopback ports. Grafana grants anonymous Viewer access on this private stack and generates a random initial administrator password inside the container. Keep both services local.

Prometheus polls `http://app:8080/metrics` every ten seconds and retains samples for 24 hours. An unavailable PostgreSQL outbox also makes the scrape fail. Submit a batch to see the revision advance. Repeatedly load the latest view to exercise Redis. Historical views and previews bypass the cache, so the ratio has gaps during idle periods. Kafka rates count notifications including retries. The outbox measures unpublished revisions only.

Stop the stack with `docker compose -f compose.yaml -f compose.monitoring.yaml down`. Named database, Kafka and metrics volumes survive this command.
