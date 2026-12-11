# ModelDev 1.6.0 KFP authorization

These nine objects reproduce the fixed objects emitted by the supplied
ModelDev source commit `15356273949a577ba4f06bf1abe85e104e049ffc`:
`deploy/modeldev-tenant-policy/render.py` (`sha256:50d46fc30d74a235e296facf3af98ae81e4a61cb622c8fedd6f3cc3013f4108d`),
and `docs/execution/records/MODELDEV-TENANT-ENV-20261101/contracts/kfp-rbac.md`
(`sha256:37ac764c9878250ca73bfe6a2f933c2fa78e4cbc6d32814a883340cc6c48f03b`).

The tenant-scoped RoleBindings are deliberately absent: the pinned ModelDev
environment owner creates them per validated tenant namespace.
These resources grant neither bootstrap CREATE/bind permissions nor a
cluster-wide tenant binding; the native admission policies and their installation
must precede granting those bootstrap permissions.
