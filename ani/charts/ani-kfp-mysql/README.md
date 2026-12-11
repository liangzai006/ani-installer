# KFP MySQL

MySQL 8.4.11 provides the `mlpipeline` and `metadb` databases for KFP 2.16.0.
The native KubeKey KFP module installs this chart before the KFP backend.
The image is supplied through the offline registry; credentials are references
to component-owned Secrets.

MySQL uses a dedicated `ani_kfp` account limited to the two databases.
The container's `postStart` hook runs the existing initialization script through
the local MySQL socket on each container start, including an existing data
directory. It waits for the official entrypoint to set the root password.
Missing databases, the application account and its grants are completed on
retry. Existing databases, account passwords and application data are preserved.
A failed hook fails the container start, allowing the same setup to run again.
Native password support is enabled for the pinned
ML Metadata server, as in the KFP 2.16.0 manifests. The persistent volume is
retained if the Helm release is deleted. Existing PVCs or credentials without
matching installer state are not adopted or silently replaced. This resumes
the KFP database/account setup; it does not repair an incomplete or damaged
MySQL system data directory. Volumes are not deleted and credentials are not
regenerated for recovery.

The SQL runs after system database initialization: MySQL restricts account
management statements in `init_file` during `--initialize`.
See the [MySQL initialization documentation](https://dev.mysql.com/doc/refman/8.4/en/data-directory-initialization.html).

Helm rendering and a simulated initialization check are not a real MySQL or
cluster installation test.
