# ANI Resource Chart

## Resource installation

KK runs Resource in `full` mode with both Instance and VM support.
Before upgrading an existing site, follow the [Namespace migration procedure](https://cnb.cool/ani-stack/ani-resource-service/-/blob/036c794f61495fd8a45cd8232695254cbc6dfcd0/deploy/kubernetes/README.md).
The admission policies read `ani.io/resource-tenant-id` on tenant Namespaces.
VM ServiceAccounts retain their network identity. Resource sets
`denglinai.com/webhook=ignore` when creating a tenant Namespace.
During tenant opening, Resource creates the `workload` ServiceAccount and
the namespaced permissions for instances, image pulls, VM image uploads and
network access. The Chart supplies the provisioner's RBAC and admission policies.
For tenants created after installation, grant the additional storage and VM
permissions manually as described below.
For existing LEGACY tenants, apply the upstream instance Role and RoleBinding in the
managed instance namespace. [Resource instance RBAC](https://cnb.cool/ani-stack/ani-resource-service/-/blob/036c794f61495fd8a45cd8232695254cbc6dfcd0/deploy/rbac/instance/README.md)

Leave `runtime.instance.Service.ServiceAccount` at `workload` for this flow.
Setting another name requires an existing account in each tenant namespace.
The explicit `governance.tenantNamespaces` list supplies additional static
permissions.

KK prepares `governance.runtimeSecret` with `config.yaml`, `instance.json`
and `vm.json`. It sets `image.enabled` to `true` in the runtime configuration
for image initialization. The same Secret holds private keys, Harbor
credentials, the keyring and CA files. They are copied to `/run/ani-resource/<key>` as
regular mode-0600 files. `database.dsn` and `compute.json` are reserved names.
Do not put secrets in Helm values. The client certificate Secret
`governance.clientTlsSecret` must contain `ca.crt`, `tls.crt` and `tls.key`.
Instance/VM use `/run/ani-resource/database.dsn` and the same cluster UUID as
Compute. Set the configured terminal listener to `governance.terminalPort`.
Changes to copied Secrets require a controlled rollout.

KK prepares `runtime.configuration.image.robot_name_prefix` from Harbor's
`GET /api/v2.0/configurations` response using the existing admin credential and
verified Harbor CA. It writes the returned value to the runtime Secret on both
installation and upgrade; it does not assume `ani-` or `robot$`.
`spec.ani.resource.vm.defaultDNSServers` overrides
`runtime.vm.Service.DefaultDNSServers`; omission retains the previous installer's
default `[114.114.114.114]`. Set this list to the site's VM DNS servers.

Resource exposes the Inference volume-reference API on
`service.name:storageRuntime.port` (default `ani-resource-grpc:19095`).
The listener reuses the existing server certificate and CA under
`/service-identity`. Inference uses its
`ani-inference-service` client identity. Package the Resource binary containing
the storage runtime and volume-reference schema: the existing compute migration
Hook applies `20261210104134_inference_volume_references.sql` with the configured runtime role.

## Tenant access

Helm binds the Storage role `ani-storage-tenant` to the Resource
ServiceAccount in each namespace listed in `spec.ani.resource.tenantNamespaces`.
Helm does not discover tenants. After Resource opens a new tenant, run the
following command as an administrator from the repository or extracted
artifact root. Replace the example UUID with the Resource tenant UUID.

```sh
bash ani/charts/ani-resource/scripts/grant-tenant-access.sh tenant-00000000-0000-0000-0000-000000000001
```

The script binds `ani-storage-tenant` for PVC and Notebook operations and
`ani-resource-vm-workload` and `ani-resource-vm-image-source` for VMs and
DataVolumes. Each grant uses the account from the corresponding Resource
binding in that namespace. Missing source bindings and existing grants are
skipped. Run the script again if the tenant namespace is recreated.

## Database initialization

Helm runs the compute (including Instance/VM), network,
image and central (Sandbox) Atlas targets as ordered pre-install and pre-upgrade hooks. On initial install,
an additional hook initializes the Image platform project after those migrations.
The 3.1 migration now also runs this idempotent hook on pre-upgrade, so a failed
first installation can finish through the native Helm upgrade path. It reuses
the application idempotency key.
This Chart first creates or reuses the compute/network/image databases, owner/runtime
roles and DSN-only Secrets with the common Atlas image. The database Hook runs
in the PostgreSQL namespace and mounts its existing administrator Secret. It
merges Network/Image DSNs into the existing runtime Secret without changing
signing/encryption keys or other fields. The remaining Resource preparation
supplies non-database persistent identities and runtime inputs.
The Chart carries the upstream `atlas.hcl`, SQL, and `atlas.sum` files from
[Resource v1.8.0-rc.2](https://cnb.cool/ani-stack/ani-resource-service/-/tree/512e0632b7bb105aa7c80e7ff411d17774aa8ae6).
When updating Resource, refresh these files together under `files/atlas`.
The migration Hooks mount them read-only from an immutable ConfigMap. Atlas
validates the original checksums and applies each target using its
configured owner DSN and runtime role. The compute and central targets retain
the existing shared compute database and use separate Atlas revision schemas;
network and image retain their dedicated databases. Source schema changes are
versioned SQL supplied by Resource; the retired Go migration flags are not invoked.
For a rolling upgrade from pre-resize Resource, the old replicas can write CREATE
records after the compute migration. Once those replicas have exited and before
opening the instance API, apply the upstream idempotent SQL to the compute database.
[Resource resize backfill](https://cnb.cool/ani-stack/ani-resource-service/-/blob/036c794f61495fd8a45cd8232695254cbc6dfcd0/scripts/ops/sql/backfill-instance-resize-current-compute.sql)

Successful hook resources are cleaned up; failed hooks remain for inspection.
The Chart prepares the owner and runtime Secrets before its schema Hooks run.
Do not put owner credentials in the runtime Secret. A ready Pod does not verify
tenant provisioning, authorization, or instance and VM operations.

## Runtime identity

The server runs as UID/GID 65532 with a read-only root filesystem and
uses the ServiceAccount named by `governance.serviceAccountName`.
The database migration hooks run before the Deployment starts.

`database.runtimeSecret` contains the runtime account DSN under
`database.runtimeDSNKey`. `database.migrationSecret` contains the owner DSN under
`database.migrationDSNKey`; the running Deployment never mounts that Secret.
`database.runtimeRole` must identify the same role as the runtime
DSN. `compute.clusterID` is the stable nonzero platform cluster UUID and must
match Governance’s registration.

Resource rejects symlinked and group-readable private configuration files.
Kubernetes Secret projection uses symlinks, so nonroot init containers copy
the relevant DSN into a memory-backed `emptyDir` and write regular mode-0600
files. The running container mounts these private files read-only. Editing a
DSN Secret therefore requires a controlled rollout to refresh the copy.

The installer creates and awaits `tls.serverSecret` before installation. Its
certificate must contain the exact DNS SAN `ani-network-service`; Resource
requires TLS 1.3 and accepts only the trusted single-SAN `ani-governance`
client identity. `tls.caSecret` and `tls.caKey` provide the same issuer CA
that signs the Governance client certificate. The TLS files remain projected,
but the binary loads its certificate at startup, so certificate renewal also
requires a controlled rollout.

Readiness and startup probes call `/readyz` on the internal admin port;
liveness calls `/healthz`. Real PostgreSQL schema/role readiness is part of
the compute composition. These probes do not claim a tenant has permissions,
that an enabled CPU preset exists, or that inference scheduling has passed.
The gRPC and admin ports are exposed only through the ClusterIP Service
`service.name`, which defaults to `ani-resource-grpc`.

