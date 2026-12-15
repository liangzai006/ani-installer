# ModelDev material tools

The pipeline compiler, Go material renderer, training entries and reference
manifest correspond to ModelDev commit `658066c04fe19bdefe81f928b6a1a14020bd858c`.
The offline Python archive supplies the Fedora root filesystem and KFP 2.16.0
wheels. The compiler image build takes the renderer and training sources from
the matching ModelDev checkout.

KK binds the site's training image registrations, runtime capability reports
and workspace storage class to the four pipeline profiles. Each generated
material includes the profile's workspace access mode. The sealed bundle
includes the upstream reference identifiers; real site Pipeline and Version
IDs are resolved from the four definitions published to KFP by the Job.
