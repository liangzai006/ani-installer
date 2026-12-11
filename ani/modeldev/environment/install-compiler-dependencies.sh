#!/usr/bin/env bash
set -euo pipefail
source "${1:?parameters.sh}"
archive=${2:?offline Python dependency archive}
root="$ANI_WORK_DIR/material-fedora"
mkdir -p "$ANI_WORK_DIR/kfp-wheels" "$root"
tar -xzf "$archive" -C "$ANI_WORK_DIR/kfp-wheels"
if [[ ! -f $root/etc/fedora-release ]]; then
  tar -xf "$ANI_WORK_DIR/kfp-wheels/fedora-rootfs.tar" -C "$root"
fi
mkdir -p "$root/modeldev/wheels" "$root/modeldev/kfp-python"
version=$(chroot "$root" /usr/bin/python3 -c 'import sys; print("py%d%d" % sys.version_info[:2])')
cp "$ANI_WORK_DIR/kfp-wheels/$version/"*.whl "$root/modeldev/wheels/"
for wheel in "$root/modeldev/wheels/"*.whl; do
  chroot "$root" /usr/bin/python3 -m zipfile -e "/modeldev/wheels/${wheel##*/}" /modeldev/kfp-python
done
