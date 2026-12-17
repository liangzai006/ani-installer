-- Inference references share the existing physical PVC name guard with
-- Instance and Storage. A stopped Inference service releases its references.
CREATE TABLE instance.inference_volume_reference_heads (
 tenant_id uuid NOT NULL,
 service_id uuid NOT NULL,
 generation bigint NOT NULL CHECK (generation > 0),
 PRIMARY KEY (tenant_id, service_id)
);

CREATE TABLE instance.inference_volume_references (
 tenant_id uuid NOT NULL,
 service_id uuid NOT NULL,
 cluster_id uuid NOT NULL,
 namespace text NOT NULL,
 pvc_name text NOT NULL,
 PRIMARY KEY (tenant_id, service_id, cluster_id, namespace, pvc_name),
 FOREIGN KEY (tenant_id, service_id) REFERENCES instance.inference_volume_reference_heads (tenant_id, service_id)
);

CREATE INDEX inference_volume_references_name ON instance.inference_volume_references (cluster_id, namespace, pvc_name);

GRANT SELECT, INSERT, UPDATE, DELETE ON instance.inference_volume_reference_heads, instance.inference_volume_references TO "{{ .runtime_role_identifier }}";
