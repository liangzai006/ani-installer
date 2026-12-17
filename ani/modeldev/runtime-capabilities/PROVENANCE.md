# ModelDev runtime capabilities

The `v1.8.0-rc.2` CPU and GPU images use the identical training runtime layers
described below and carry a replacement step binary from ModelDev commit
`be6c297d01169945a61c01f2cf1c6eb747745631`. The release manifests retain the
previous layers in order and append only `/ani-modeldev-step`. The runtime
inspector reads the Python entrypoint, converter, packages, and templates from
the unchanged layers. The RC.2 reports use the previous measured capabilities
with the new image reference and a recomputed capability checksum.

| Mode | RC.2 amd64 manifest digest |
| --- | --- |
| CPU | `sha256:6fb49600991947a50a7abdcb72fad56ab59d374c3547284e591e7dead8b084ae` |
| GPU | `sha256:e9fdf32e5d913fbfa3ab152b4165df7aa705c1e7213fa6227df0b6aefeb422ec` |

The previous CPU and GPU reports were collected from the published
`ani-modeldev-training-cpu:main-658066c` and
`ani-modeldev-training-gpu:main-658066c` images, built from ModelDev commit
`658066c04fe19bdefe81f928b6a1a14020bd858c` with the preserved configurable
training-base build argument. Both use the upstream official LlamaFactory
AMD64 base pinned at `sha256:eb5e106d93e47532e4b72f5995232624b704edea1c1c79468ddcd2ceffa14b4b`
and embed the step binary built from this commit.

The native `inspect_runtime.py` ran inside each final amd64 image with
networking disabled. The report filename is the image's amd64 manifest digest:
CPU `42dfc65ee287cb3aa287e7010f255266ba1c751fce1ab99e3133d6a91dd60ce6`,
GPU `373dd70897ba852da1fbb0d0c15a83fd0b76966e5269b5fa01fa925746ac9fa6`.
The installer binds these packaged reports to Resource's registered image
reference. Collection does not start a training job or require a GPU;
installation does not start inspection Pods or preload images on nodes.
