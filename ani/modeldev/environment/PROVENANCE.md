# ModelDev material tools

The pipeline compiler and reference material manifest follow ModelDev commit
`ac7d034cb9100e75b2e7bf3cd2ea2ef131e8c34e`. The original Go material renderer and
training sources in the offline compiler archive remain byte-identical across
this source update.

The native KK compile and material phases still bind site images, registered
training image identities and storage. They use the upstream material's reference
Pipeline IDs, as the upstream Chart does when `kfpRegistrations` is empty.
`platform_config.py` writes empty deployment Pipeline/Version IDs. Installation
does not publish to KFP. The first business Ensure resolves registrations by name.

The source-derived `bundle.py`, `render.py` and `platform_config.py` contain these
KK adaptations. The upstream tools in `../tools/` publish the four site IR files
manually before business use; their returned IDs need not be written into values.
