# Running piplon

piplon is one process, `piplon run`, that probes, stores, judges and notifies, with one SQLite file as its store. A few things hold wherever it runs:

- **One writer per store.** Run one `piplon run` per store file. `piplon serve` may run beside it on the same file: it only reads.
- **One agent per network.** piplon measures the path from where it runs. To compare regions or networks, run one agent in each; piplon does not route through anything.
- **Keys stay on the host.** They come from environment variables named in the config (`${VAR}`), or, for Bedrock, from the AWS credential chain. piplon never logs them, never stores them and never sends them anywhere but to the provider.
- **It stops cleanly.** On SIGINT or SIGTERM, `piplon run` finishes or abandons the probes in flight and exits within 5 seconds.

Every field used below is in [CONFIG.md](CONFIG.md), and what piplon writes in [OUTPUTS.md](OUTPUTS.md).

## What was checked, and what was not

Read this before relying on a section. What names a release was checked on its release candidates, `0.1.0-rc.1` and `0.1.0-rc.2`, built by the same workflow and configuration as `0.1.0`, and on `0.1.1` where a row says so.

| | Checked end to end | How |
|---|---|---|
| Container image | yes | built from the `Dockerfile` and run with Docker 27.3.1 on linux/arm64: runs as `nonroot`, writes its store in `/var/lib/piplon` with and without a fresh named volume, answers `/healthz`, `/readyz` and `/metrics` on 9464, and stops on `docker stop` with exit code 0 in under a second |
| The Docker commands below | yes | run as written on this page with the published image, `0.1.0-rc.1`, and with an image built from the repository, with Docker 27.3.1 on linux/arm64, the Anthropic target swapped for a local one so that no request went out with a fake key: `/readyz`, `/healthz` and `/metrics` answer, the store lands in the named volume owned by 65532, the key is not in the logs, `docker stop` exits 0 at once |
| Laptop | yes | `piplon run` and `piplon serve` on macOS, through development and the recordings; `go install …@v0.1.0-rc.1` on macOS arm64, whose `piplon version` names the version; with the Homebrew binary of `0.1.0-rc.2` in an empty directory, `piplon run` says to run `piplon init`, `piplon init` writes `anthropic-direct` and `openrouter` compared with it, and `piplon check` passes on both (exit 0) |
| Configs on this page | yes | a test parses every `piplon.yaml` on this page, the ConfigMap's included |
| Kubernetes manifests | **in part** | a test checks they are valid YAML, name their `apiVersion`, `kind` and name, and that the Deployment runs one replica, recreated; they were **not** applied to a cluster. Before using them, run `kubectl apply --dry-run=server -f piplon.yaml` against yours |
| ServiceMonitor scraped by Prometheus Operator | **no** | not run against an operator |
| IRSA for Bedrock on EKS | **no** | not run on EKS; the IAM policy and the annotation follow the AWS documentation, not a test |
| EKS Pod Identity | **no** | mentioned only |
| systemd unit | **no** | not run on a Linux host; check it with `systemd-analyze verify piplon.service` |
| Published images | yes | `0.1.0-rc.1` pulled without logging in; `piplon version` run on linux/amd64 and linux/arm64. The `0.1.1` image index, read without logging in, lists linux/amd64 and linux/arm64; that image was not run |
| Release binaries | yes, for darwin/arm64 and linux/amd64 | `0.1.0-rc.1`: the README commands run as written, from download to `piplon version`; the other archives checked against the signed checksums only. `0.1.1` on linux/amd64: the archive matches `checksums.txt` (its cosign signature was not checked), `piplon version` and `piplon -v` name `0.1.1`, and in an empty directory with no key set, `piplon run` says to run `piplon init`, `piplon init` writes every target commented out (exit 0), and a second `piplon init` refuses to overwrite it (exit 1) |
| Homebrew tap | yes, for macOS arm64 | with Homebrew 7.0.22 on macOS arm64, without a prior `brew trust`: `brew install --cask piplon-sh/tap/piplon` of `0.2.0-rc.2`; the binary has no quarantine attribute and `piplon version` runs, with no Gatekeeper prompt. From the `0.1.1` formula: `brew uninstall --formula piplon`, then the same install; with the formula left in place, the cask installs but `/opt/homebrew/bin/piplon` stays on `0.1.1`. Not run on Linux |

## On a laptop

```sh
go install github.com/piplon-sh/piplon/cmd/piplon@latest   # Go 1.26 or later
piplon init    # write piplon.yaml for the keys in your environment
piplon check   # probe each target once
piplon run
```

On a terminal, `piplon run` redraws a table every second; stop it with Ctrl+C. The store is `./piplon.db` unless `store.path` says otherwise. To see the dashboard and the metrics without a second config, set `serve.listen: 127.0.0.1:9464`, or run `piplon serve -c piplon.yaml` in another terminal on the same store.

To try piplon with no key and no cost, probe a local Ollama model:

```yaml
# piplon.yaml
targets:
  - name: local
    format: ollama
    model: llama3.2
```

## systemd

A dedicated user, the config in `/etc/piplon`, the store in `/var/lib/piplon`:

```sh
sudo useradd --system --home-dir /var/lib/piplon --shell /usr/sbin/nologin piplon
sudo install -m 0755 "$(go env GOPATH)/bin/piplon" /usr/local/bin/piplon
sudo install -d -m 0750 -g piplon /etc/piplon
sudo install -m 0640 -g piplon piplon.yaml /etc/piplon/piplon.yaml
sudo install -m 0640 -g piplon piplon.env /etc/piplon/piplon.env   # the keys, KEY=value lines
```

The config points the store at the state directory, and serves on loopback for a local Prometheus:

```yaml
# piplon.yaml
targets:
  - name: anthropic-direct
    format: anthropic
    url: https://api.anthropic.com
    model: claude-haiku-5-5
    key: ${ANTHROPIC_API_KEY}
store:
  path: /var/lib/piplon/piplon.db
serve:
  listen: 127.0.0.1:9464
```

`/etc/systemd/system/piplon.service`:

```ini
[Unit]
Description=piplon, an independent probe for LLM provider APIs
Wants=network-online.target
After=network-online.target

[Service]
User=piplon
Group=piplon
EnvironmentFile=/etc/piplon/piplon.env
ExecStart=/usr/local/bin/piplon run --config /etc/piplon/piplon.yaml
StateDirectory=piplon
WorkingDirectory=/var/lib/piplon
Restart=on-failure
RestartSec=10
TimeoutStopSec=10
NoNewPrivileges=true
ProtectSystem=strict
ProtectHome=true
PrivateTmp=true

[Install]
WantedBy=multi-user.target
```

```sh
sudo systemctl daemon-reload
sudo systemctl enable --now piplon
journalctl -u piplon -f
```

Without a terminal, `piplon run` writes one JSON line per probe, which journald keeps. `StateDirectory` creates `/var/lib/piplon` for the service's user, the only place `ProtectSystem=strict` leaves writable; `ProtectHome` hides home directories, so on EC2 give Bedrock targets an instance role rather than a profile in a home directory.

## Docker

The image is `ghcr.io/piplon-sh/piplon`, tagged with each version, for linux/amd64 and linux/arm64. To build one from the repository instead, tag it `piplon:local` and use that name below; the `Dockerfile` copies a binary built for Linux:

```sh
CGO_ENABLED=0 GOOS=linux go build -o piplon ./cmd/piplon
docker build -t piplon:local .
```

The image runs `piplon run --config /etc/piplon/piplon.yaml` as user `nonroot` (65532), in `/var/lib/piplon`, where the default `store.path` puts the store. Mount a volume there to keep it, mount the config read-only, pass the keys as environment variables, and set `serve.listen` to `:9464` to reach the endpoints from outside the container:

```yaml
# piplon.yaml
serve:
  listen: ":9464"
targets:
  - name: anthropic-direct
    format: anthropic
    url: https://api.anthropic.com
    model: claude-haiku-5-5
    key: ${ANTHROPIC_API_KEY}
```

```sh
docker run -d --name piplon \
  -v piplon-data:/var/lib/piplon \
  -v "$PWD/piplon.yaml:/etc/piplon/piplon.yaml:ro" \
  --env-file piplon.env \
  -p 127.0.0.1:9464:9464 \
  ghcr.io/piplon-sh/piplon:0.1.1
curl -s http://127.0.0.1:9464/readyz
docker logs -f piplon
docker stop piplon
```

A named volume mounted on `/var/lib/piplon` takes the directory's owner, `nonroot`, so piplon can write to it. A host directory mounted there must be writable by uid 65532.

## Kubernetes

One Deployment with one replica and the `Recreate` strategy, since one SQLite file has one writer: a rolling update would run two for a while. The store is on a PersistentVolumeClaim, the config in a ConfigMap, the keys in a Secret. The container runs as non-root with a read-only root filesystem; `/tmp` is an `emptyDir`.

```yaml
apiVersion: v1
kind: ServiceAccount
metadata:
  name: piplon
  annotations:
    # For Bedrock with IRSA, see below; leave it out otherwise.
    eks.amazonaws.com/role-arn: arn:aws:iam::111122223333:role/piplon-probe
---
apiVersion: v1
kind: ConfigMap
metadata:
  name: piplon
data:
  piplon.yaml: |
    serve:
      listen: ":9464"
    store:
      path: /var/lib/piplon/piplon.db
    targets:
      - name: anthropic-direct
        format: anthropic
        url: https://api.anthropic.com
        model: claude-haiku-5-5
        key: ${ANTHROPIC_API_KEY}
      - name: bedrock-eu-west-1
        format: bedrock
        region: eu-west-1
        model: eu.anthropic.claude-sonnet-4-6
    notify:
      slack: ${SLACK_WEBHOOK}
---
apiVersion: v1
kind: Secret
metadata:
  name: piplon
type: Opaque
stringData:
  # Placeholders: create the Secret from your secret manager, not from this file.
  ANTHROPIC_API_KEY: replace-me
  SLACK_WEBHOOK: https://hooks.slack.com/services/replace-me
---
apiVersion: v1
kind: PersistentVolumeClaim
metadata:
  name: piplon-data
spec:
  accessModes: [ReadWriteOnce]
  resources:
    requests:
      storage: 1Gi
---
apiVersion: apps/v1
kind: Deployment
metadata:
  name: piplon
  labels:
    app.kubernetes.io/name: piplon
spec:
  replicas: 1
  strategy:
    type: Recreate
  selector:
    matchLabels:
      app.kubernetes.io/name: piplon
  template:
    metadata:
      labels:
        app.kubernetes.io/name: piplon
    spec:
      serviceAccountName: piplon
      terminationGracePeriodSeconds: 15
      securityContext:
        runAsNonRoot: true
        runAsUser: 65532
        runAsGroup: 65532
        fsGroup: 65532
      containers:
        - name: piplon
          image: ghcr.io/piplon-sh/piplon:0.1.1
          args: ["run", "--config", "/etc/piplon/piplon.yaml"]
          envFrom:
            - secretRef:
                name: piplon
          ports:
            - name: http
              containerPort: 9464
          livenessProbe:
            httpGet:
              path: /healthz
              port: http
          readinessProbe:
            httpGet:
              path: /readyz
              port: http
          resources:
            requests:
              cpu: 10m
              memory: 64Mi
            limits:
              memory: 256Mi
          securityContext:
            allowPrivilegeEscalation: false
            readOnlyRootFilesystem: true
            capabilities:
              drop: [ALL]
          volumeMounts:
            - name: config
              mountPath: /etc/piplon
              readOnly: true
            - name: data
              mountPath: /var/lib/piplon
            - name: tmp
              mountPath: /tmp
      volumes:
        - name: config
          configMap:
            name: piplon
        - name: data
          persistentVolumeClaim:
            claimName: piplon-data
        - name: tmp
          emptyDir: {}
---
apiVersion: v1
kind: Service
metadata:
  name: piplon
  labels:
    app.kubernetes.io/name: piplon
spec:
  selector:
    app.kubernetes.io/name: piplon
  ports:
    - name: http
      port: 9464
      targetPort: http
---
apiVersion: monitoring.coreos.com/v1
kind: ServiceMonitor
metadata:
  name: piplon
  labels:
    app.kubernetes.io/name: piplon
    # Add the label your Prometheus selects ServiceMonitors by, often release: <name>.
spec:
  selector:
    matchLabels:
      app.kubernetes.io/name: piplon
  endpoints:
    - port: http
      path: /metrics
      interval: 30s
```

`/healthz` answers while the process runs, and `/readyz` while the store is readable; neither depends on how recent the probes are, so a provider outage never restarts the pod. The ServiceMonitor needs the Prometheus Operator's CRD; without it, scrape the Service's `/metrics` your usual way.

### Bedrock with IRSA

A Bedrock target takes its credentials from the AWS chain, so on EKS give the pod a role: **this was not tested on EKS.** The ServiceAccount above carries the role's ARN in `eks.amazonaws.com/role-arn`; EKS then sets `AWS_ROLE_ARN` and `AWS_WEB_IDENTITY_TOKEN_FILE` in the pod, which the chain reads. Leave `profile` out of the target. If the role is wrong, `piplon run` stops at start with one line naming the target, before it opens the store.

The role needs a trust policy for your cluster's OIDC provider and the ServiceAccount (`eksctl create iamserviceaccount` writes both), and this permission policy, here for the example's model; an `eu.` inference profile may route to any EU region, hence the `*` in the foundation model's ARN:

```json
{
  "Version": "2012-10-17",
  "Statement": [
    {
      "Effect": "Allow",
      "Action": ["bedrock:InvokeModel", "bedrock:InvokeModelWithResponseStream"],
      "Resource": [
        "arn:aws:bedrock:eu-west-1:111122223333:inference-profile/eu.anthropic.claude-sonnet-4-6",
        "arn:aws:bedrock:*::foundation-model/anthropic.claude-sonnet-4-6"
      ]
    }
  ]
}
```

The account also needs access to the model in that region: Anthropic's use case form submitted once, and a model the account is offered. When Bedrock refuses, piplon's probable cause names which: access denied by IAM, the use case form missing, a model the account is not offered, or an account still being verified.

EKS Pod Identity works too, through the same chain: associate the role with the ServiceAccount and drop the annotation. It was not tested either.
