# ModelDev runtime capabilities

The current CPU and GPU reports were collected from the published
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
