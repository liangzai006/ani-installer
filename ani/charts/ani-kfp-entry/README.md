# KFP TLS entry

This chart and its KK Role prepare the TLS entry used by ModelDev for KFP
2.16.0. They are not connected to the main installation flow. The proxy uses
the reference deployment's fixed HTTP and gRPC backends, forwards Bearer
credentials and rejects/clears the reference identity headers. Visualization
routes are intentionally unavailable. It requires the backend Service to exist
first and a working ClusterIssuer; it does not install KFP or issue KFP tokens.

This entry alone does not prove tenant authorization or prevent access to the
backend by another route. The KFP installation must establish the complete
network and TokenReview/SAR security contract, then run real positive and
negative checks. Certificate renewal updates the mounted Secret but Nginx must
be rolled out or reloaded to serve the new certificate; automatic renewal
reload is not yet implemented. Configuration rendering is not live validation.
