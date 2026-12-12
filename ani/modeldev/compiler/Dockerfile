FROM scratch AS fedora
ADD fedora-rootfs.tar /

FROM fedora AS dependencies
COPY py313/ /wheels/
RUN mkdir -p /opt/kfp-python && for wheel in /wheels/*.whl; do /usr/bin/python3 -m zipfile -e "$wheel" /opt/kfp-python || exit; done

FROM fedora
ADD --chmod=0555 --checksum=sha256:020468de7539ce70ef1bceaf7cde2e8c4f2ca6c3afb84642aabc5c97d9fc2a0d https://github.com/jqlang/jq/releases/download/jq-1.8.1/jq-linux-amd64 /usr/bin/jq
COPY --from=dependencies /opt/kfp-python/ /opt/kfp-python/
COPY --chmod=0555 modeldev-execution-materials /opt/modeldev/renderer
COPY --chmod=0555 material-sources/training/ /opt/modeldev/training/
COPY --chmod=0555 environment/ /opt/modeldev/environment/
COPY --chmod=0555 pipelines/ /opt/modeldev/pipelines/
ENV PYTHONPATH=/opt/kfp-python PYTHONDONTWRITEBYTECODE=1 TMPDIR=/work
USER 10001:10001
ENTRYPOINT ["/bin/bash", "/opt/modeldev/environment/compile-materials.sh"]
