#!/bin/sh
# Run from the container's postStart hook for new and existing data directories.
set -eu
: "${MYSQL_ROOT_PASSWORD:?missing root credential}" "${KFP_MYSQL_PASSWORD:?missing KFP credential}"
case "$KFP_MYSQL_PASSWORD" in ''|*[!A-Za-z0-9_-]*) echo 'invalid KFP password' >&2; exit 1 ;; esac
export MYSQL_PWD="$MYSQL_ROOT_PASSWORD"
# The official entrypoint sets the root password before our SQL can run.
remaining=150
until mysql --protocol=socket --user=root -Nse 'SELECT 1' >/dev/null 2>&1; do
  remaining=$((remaining - 1))
  if [ "$remaining" -eq 0 ]; then
    echo 'MySQL is not ready for KFP database initialization' >&2
    exit 1
  fi
  sleep 2
done
{
  printf "CREATE DATABASE IF NOT EXISTS \`mlpipeline\` CHARACTER SET utf8mb4;\n"
  printf "CREATE DATABASE IF NOT EXISTS \`metadb\` CHARACTER SET utf8mb4;\n"
  printf "CREATE USER IF NOT EXISTS 'ani_kfp'@'%%' IDENTIFIED WITH mysql_native_password BY '%s';\n" "$KFP_MYSQL_PASSWORD"
  printf "GRANT ALL PRIVILEGES ON \`mlpipeline\`.* TO 'ani_kfp'@'%%';\n"
  printf "GRANT ALL PRIVILEGES ON \`metadb\`.* TO 'ani_kfp'@'%%';\n"
} | mysql --protocol=socket --user=root
