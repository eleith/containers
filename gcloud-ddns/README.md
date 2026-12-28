# ☁️ Google Cloud DDNS

Updates one existing Google Cloud DNS A record to the host's public IPv4
address.

## 🛠 Usage

Enable the Cloud DNS API and create a dedicated service account. Grant it
`dns.resourceRecordSets.get`, `dns.resourceRecordSets.update`, and
`dns.changes.create` for the target zone.

```bash
docker run --rm \
  --user "$(id -u):$(id -g)" \
  --mount type=bind,src=/path/to/gcloud.json,dst=/run/secrets/gcloud.json,readonly \
  ghcr.io/eleith/containers-gcloud-ddns \
  --zone example-com-public --dry-run example.com home
```

| Argument | Description |
|----------|-------------|
| `--zone` | Required. Cloud DNS managed-zone name or ID, not the DNS domain. |
| `--project` | Override the key's `project_id` if the zone lives in another project or the key omits it. |
| `--dry-run` | Check the public IP and existing record without submitting a DNS change. Requires authentication and read access. |
| `--ip-source` | `porkbun` (default) or `ipify`. Neither lookup needs credentials. |
| `domain` | Zone's DNS name without a trailing dot, such as `example.com`. |
| `name` | Relative record name, such as `home` or `services.home`; use `""` for the zone apex. |

## ✅ Tests

Tests use mocked HTTP requests and don't need a live key or DNS zone.

```bash
(cd gcloud-ddns && go test ./... && go vet ./...)
```
