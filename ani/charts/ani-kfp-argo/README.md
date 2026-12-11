# KFP Argo controller

This chart is a preparation component for KFP 2.16.0. The Installer's
`ani/kfp-argo` Role references it, but the Role is not yet part of the main
installation flow. It deploys only the cluster-scoped Argo 3.7.3 workflow
controller, its minimal CRDs and upstream controller RBAC. It has no Argo
Server or UI.

The CRDs and controller ClusterRole, Role and aggregate roles are unchanged
from Argo Workflows v3.7.3; these files also match the Argo manifests vendored
by the KFP 2.16.0 source snapshot. Source tar SHA256:
`971f797616aea76d835a239346275ae1122fe0396ca485c1f41828f03317333e`.
The controller's executor configuration follows the observed reference
deployment: it does not add the upstream SeaweedFS artifact repository. Both
controller and executor images must be explicit offline references.

Argo's controller has cluster-wide permissions. The Role refuses to adopt
conflicting CRDs, roles and controller resources on a fresh install. Helm does
not upgrade existing objects in `crds/`; CRD upgrades need a separate reviewed
path. KFP authentication, storage and tenant authorization are not provided by
this chart. Rendering is not cluster or training acceptance.
