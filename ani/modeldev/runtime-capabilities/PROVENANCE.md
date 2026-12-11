# ModelDev runtime capabilities

The current CPU and GPU reports were collected from the published
`ani-modeldev-training-cpu:main-ac7d034` and
`ani-modeldev-training-gpu:main-ac7d034` images, built from ModelDev commit
`ac7d034cb9100e75b2e7bf3cd2ea2ef131e8c34e` with the preserved configurable
training-base build argument. Both use the upstream official LlamaFactory
AMD64 base pinned at `sha256:eb5e106d93e47532e4b72f5995232624b704edea1c1c79468ddcd2ceffa14b4b`
and embed the step binary built from this commit.

The native `inspect_runtime.py` ran inside each final amd64 image with
networking disabled. The report filename is the image's amd64 manifest digest:
CPU `f02cde7dd6e4f0f5d52c4a026f96befd5a0a9e404751944f49a93616e5f81185`,
GPU `7345155125766b139ec4cc0b3dbb33679165e474e7bec712fec819783937747b`.
The installer binds these packaged reports to Resource's registered image
reference. Collection does not start a training job or require a GPU;
installation does not start inspection Pods or preload images on nodes.
