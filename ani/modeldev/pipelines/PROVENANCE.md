# ModelDev pipeline compiler

`cpu_p01.py` and `requirements.txt` come from ModelDev commit
`658066c04fe19bdefe81f928b6a1a14020bd858c`. The compiler emits the four KFP
2.16.0 profiles from the site's image and workspace configuration. The
`workspace-name` step receives the execution ID, spec hash and run ID.
