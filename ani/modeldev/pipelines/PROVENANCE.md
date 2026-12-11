# ModelDev 1.7.3 pipeline compiler

`cpu_p01.py` and `requirements.txt` are unmodified copies from ModelDev source
commit `b52a9d1c5d6811be3e7a0cde649227d261a2f520`. The native compiler task invokes
that compiler for the four fixed profiles using installer-provided inputs.
It does not publish a pipeline, supply deployment facts, or create cluster
resources. The Python environment and all transitive dependencies must be
delivered offline separately; the listed KFP packages are checked at runtime.
