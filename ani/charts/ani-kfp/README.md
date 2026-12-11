# KFP 2.16.0 backend

This is an Installer preparation chart. An initial KK Role references it, but it
is not yet called by the main installation flow. It contains the KFP 2.16.0 API, persistence agent, scheduled-workflow
controller, ML Metadata server, metadata envoy and metadata writer. It does not
install a KFP UI, cache, Viewer, Visualization, MySQL, Argo or SeaweedFS.

The baseline resources and the four multi-user ClusterRoles are from the KFP
2.16.0 manifest snapshot. Modifications select only the workloads above, set
the watchers to all namespaces, require explicit offline images and RustFS
credentials/CA, use HTTPS for the object store, and set the reference multi-user
and projected-token audience settings. Driver and launcher references are
explicit because they are execution-time images. KFP storage credentials and
the CA ConfigMap must be provisioned independently; no credential is embedded.

The chart renders the three KFP CRDs as Helm `crds/`; Helm will not update them
on upgrade. It assumes the `mysql-secret` user is authorized for `mlpipeline`
and `metadb`, and the Argo controller is already installed. The Role's prepare
phase creates the KFP-control bucket, restricted identity and shared CA; it
must run after RustFS and the client utility. The chart does not itself provide KFP's TLS entry,
the ModelDev artifact bucket, tenant policies or published flows.

This chart is not sufficient to establish tenant isolation. Its backend Service
must be protected from untrusted direct access and its TokenReview and SAR
behavior verified before use. The exact compiled image identities, RustFS trust,
permissions and real KFP startup remain unverified. Do not use a Helm render as
evidence of a safe or successful cluster installation. The Role currently
requires an internal access-guard readiness flag that no installation flow sets;
the missing policy orchestration must establish the guard before startup and
verify actual TokenReview/SAR behavior afterward.
