# Railtrace on Kubernetes

The base deploys a single writer and a ClusterIP service for HTTP and gRPC.
Recreate avoids overlapping owners of the PostgreSQL advisory lock. Upgrades
have a brief interruption. In the target namespace, provision a Secret named
`railtrace-db` with a `dsn` key, Kafka at `kafka:9092` and Redis at `redis:6379`.
Override the image in your own overlay when using a registry.

## Disposable kind sandbox

Run these commands from the repository root with Docker, kind and kubectl.
The overlay adds a seeded data set, PostgreSQL, Redis and a single KRaft broker.
It uses a public test password, plaintext connections and ephemeral storage.
Use it only in an isolated test cluster. Replacing a database pod loses its data.

```sh
kubectl kustomize deploy/k8s/base
kubectl kustomize deploy/k8s/sandbox
kind create cluster --name railtrace --wait 120s
docker build -t railtrace:local .
kind load docker-image railtrace:local --name railtrace
kubectl --context kind-railtrace create namespace railtrace
kubectl --context kind-railtrace -n railtrace apply -k deploy/k8s/sandbox
kubectl --context kind-railtrace -n railtrace rollout status deploy/railtrace --timeout=300s
kubectl --context kind-railtrace -n railtrace exec deploy/railtrace -- /railtraced -check
kubectl --context kind-railtrace -n railtrace port-forward svc/railtrace 18080:8080 19090:9090
```

In another terminal, run `curl -fsS http://127.0.0.1:18080/readyz`. Stop the
forward with Ctrl+C and remove the test cluster with `kind delete cluster --name railtrace`.
