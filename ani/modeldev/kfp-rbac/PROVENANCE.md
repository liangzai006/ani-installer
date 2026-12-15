# ModelDev KFP authorization

These nine objects come from `deploy/modeldev-tenant-policy/render.py` in
ModelDev commit `658066c04fe19bdefe81f928b6a1a14020bd858c`
(`sha256:8afed9345e64c403d9a9af3fc2ed62ea3c9f8d03e50d35a5b30a21ac7a7a95dc`).
The same renderer supplies the eight admission policy and binding templates
and the privileged roles in `../bootstrap-rbac.json`.

The tenant-scoped RoleBindings are deliberately absent: the pinned ModelDev
environment owner creates them per validated tenant namespace.
These resources grant neither bootstrap CREATE/bind permissions nor a
cluster-wide tenant binding; the native admission policies and their installation
must precede granting those bootstrap permissions.
