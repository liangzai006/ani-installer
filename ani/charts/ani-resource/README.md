# ANI Resource Chart

## Governance composition

With `governance.enabled`, the installer starts Resource in `full` mode.
During tenant opening, Resource creates the `workload` ServiceAccount and
the namespaced permissions for instances, image pulls, VM image uploads and
network access. The Chart supplies the provisioner's RBAC and admission policies.
For tenants created after installation, grant the additional storage and VM
permissions manually as described below.
For existing LEGACY tenants, apply the upstream instance Role and RoleBinding in the
managed instance namespace. [Resource instance RBAC](https://cnb.cool/ani-stack/ani-resource-service/-/blob/194ef89cc6f88c98dd3d942032d0446dde44a69e/deploy/rbac/instance/README.md)

Leave `runtime.instance.Service.ServiceAccount` at `workload` for this flow.
Setting another name requires an existing account in each tenant namespace.
The explicit `governance.tenantNamespaces` list supplies additional static
permissions. Setting `governance.enabled` to false selects compute-only mode.

Before opting in, create `governance.runtimeSecret` with a complete Resource
`config.yaml` (including server, Network, and enabled Image configuration).
If `instanceEnabled` or `vmEnabled` is set, it must also contain the
corresponding `instance.json` or `vm.json`. Supply all private keys, Harbor
credentials, keyring and CA files referenced by the configuration as additional
keys in the same Secret. They are copied to `/run/ani-resource/<key>` as
regular mode-0600 files. `database.dsn` and `compute.json` are reserved names.
Do not put secrets in Helm values. When Instance is enabled, Image runtime and
`governance.clientTlsSecret` (with `ca.crt`, `tls.crt`, `tls.key`) are required.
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

`storageRuntime.enabled` exposes the Inference volume-reference API on
`service.name:storageRuntime.port` (default `ani-resource-grpc:19095`) when
Governance and Instance are enabled. The listener reuses the existing server
certificate and CA under `/service-identity`; Inference uses its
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

In Governance mode, Helm runs the compute (including Instance/VM), network,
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
The service image exports the upstream `atlas.hcl` and raw migration directories.
The existing Hook validates their checksums and applies each target using its
configured owner DSN and runtime role. The compute and central targets retain
the existing shared compute database and use separate Atlas revision schemas;
network and image retain their dedicated databases. Source schema changes are
versioned SQL supplied by Resource; the retired Go migration flags are not invoked.
For a rolling upgrade from pre-resize Resource, the old replicas can write CREATE
records after the compute migration. Once those replicas have exited and before
opening the instance API, apply the upstream idempotent SQL to the compute database.
[Resource resize backfill](https://cnb.cool/ani-stack/ani-resource-service/-/blob/194ef89cc6f88c98dd3d942032d0446dde44a69e/scripts/ops/sql/backfill-instance-resize-current-compute.sql)

Successful hook resources are cleaned up; failed hooks remain for inspection.
The Chart prepares the owner and runtime Secrets before its schema Hooks run.
Do not put owner credentials in the runtime Secret. A ready Pod does not verify
tenant provisioning, authorization, or instance and VM operations.

## Compute composition

The installer supplies two explicit image references: the Resource service
image (using its own entrypoint) and the already packaged PostgreSQL image used
for file-copy utilities and the compute-only migration privilege check. The server
runs as UID/GID 65532 with a read-only
root filesystem, no Kubernetes token, and no Role or ClusterRole.

For a compute-only initial installation, the Chart runs a pre-install hook Job.
The existing Job first applies the compute Atlas target; a subsequent
container in the same Job revokes Instance privileges and checks the restricted
runtime's Compute access. The hook succeeds only after both steps succeed, then
Helm cleans up the Job and its temporary SQL ConfigMap. If migration or privilege
recovery fails, inspect the retained hook and verify database privileges before
retrying: the first step may have already granted Instance access. Existing
compute-only releases do not replay this migration on upgrade because the
compute target would re-grant Instance access; upgrades therefore do not apply
new Compute migrations automatically. Server startup never implicitly migrates.

`database.runtimeSecret` contains the restricted account DSN under
`database.runtimeDSNKey`. `database.migrationSecret` contains the owner DSN under
`database.migrationDSNKey`; the running Deployment never mounts that Secret.
`database.runtimeRole` must identify the same restricted role as the runtime
DSN. `compute.clusterID` is the stable nonzero platform cluster UUID; it must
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

