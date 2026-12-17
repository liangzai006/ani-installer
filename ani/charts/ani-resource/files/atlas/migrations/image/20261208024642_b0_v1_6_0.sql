-- Res image schema at v1.6.0 (c88cc8b86b09b4dbff4a7fce3aa7027e9fa888c8).

CREATE SCHEMA image;

CREATE TABLE image.commands (
    command_id uuid NOT NULL,
    space_id uuid NOT NULL,
    owner_scope text NOT NULL,
    tenant_id uuid,
    idempotency_key text NOT NULL,
    kind text NOT NULL,
    actor text NOT NULL,
    fingerprint_version integer DEFAULT 1 NOT NULL,
    fingerprint character(64) NOT NULL,
    state text NOT NULL,
    phase text DEFAULT 'reserved'::text NOT NULL,
    candidate jsonb DEFAULT '{}'::jsonb NOT NULL,
    result jsonb DEFAULT '{}'::jsonb NOT NULL,
    secret_ciphertext bytea,
    secret_key_id text,
    secret_replay_until timestamptz,
    reason text DEFAULT ''::text NOT NULL,
    version bigint DEFAULT 1 NOT NULL,
    created_at timestamptz DEFAULT clock_timestamp() NOT NULL,
    updated_at timestamptz DEFAULT clock_timestamp() NOT NULL,
    completed_at timestamptz,
    CONSTRAINT commands_actor_check CHECK (((char_length(actor) >= 1) AND (char_length(actor) <= 128))),
    CONSTRAINT commands_candidate_check CHECK ((jsonb_typeof(candidate) = 'object'::text)),
    CONSTRAINT commands_fingerprint_check CHECK ((fingerprint ~ '^[0-9a-f]{64}$'::text)),
    CONSTRAINT commands_fingerprint_version_check CHECK ((fingerprint_version = 1)),
    CONSTRAINT commands_idempotency_key_check CHECK ((idempotency_key ~ '^[A-Za-z0-9._:-]{8,128}$'::text)),
    CONSTRAINT commands_kind_check CHECK ((kind = ANY (ARRAY['enable_space'::text, 'issue_publisher'::text, 'reset_publisher'::text, 'disable_publisher'::text, 'register_image'::text, 'update_image'::text, 'unregister_image'::text]))),
    CONSTRAINT commands_owner_scope_check CHECK ((owner_scope = ANY (ARRAY['tenant'::text, 'platform'::text]))),
    CONSTRAINT commands_phase_check CHECK (((char_length(phase) >= 1) AND (char_length(phase) <= 64))),
    CONSTRAINT commands_result_check CHECK ((jsonb_typeof(result) = 'object'::text)),
    CONSTRAINT commands_state_check CHECK ((state = ANY (ARRAY['pending'::text, 'running'::text, 'retryable'::text, 'blocked'::text, 'succeeded'::text, 'failed'::text]))),
    CONSTRAINT commands_version_check CHECK ((version > 0)),
    CONSTRAINT image_command_cipher_pair CHECK (((secret_ciphertext IS NULL) = (secret_key_id IS NULL))),
    CONSTRAINT image_command_completion CHECK ((((state = ANY (ARRAY['succeeded'::text, 'failed'::text])) AND (completed_at IS NOT NULL)) OR ((state = ANY (ARRAY['pending'::text, 'running'::text, 'retryable'::text, 'blocked'::text])) AND (completed_at IS NULL)))),
    CONSTRAINT image_command_scope CHECK ((((owner_scope = 'tenant'::text) AND (tenant_id IS NOT NULL) AND (tenant_id <> '00000000-0000-0000-0000-000000000000'::uuid)) OR ((owner_scope = 'platform'::text) AND (tenant_id IS NULL))))
);

CREATE TABLE image.credentials (
    space_id uuid NOT NULL,
    owner_scope text NOT NULL,
    tenant_id uuid,
    purpose text NOT NULL,
    state text NOT NULL,
    generation bigint DEFAULT 0 NOT NULL,
    version bigint DEFAULT 1 NOT NULL,
    robot_id bigint,
    robot_name text,
    username text,
    expires_at timestamptz,
    never_expires boolean DEFAULT false NOT NULL,
    secret_ciphertext bytea,
    secret_key_id text,
    created_at timestamptz DEFAULT clock_timestamp() NOT NULL,
    updated_at timestamptz DEFAULT clock_timestamp() NOT NULL,
    CONSTRAINT credentials_generation_check CHECK ((generation >= 0)),
    CONSTRAINT credentials_owner_scope_check CHECK ((owner_scope = ANY (ARRAY['tenant'::text, 'platform'::text]))),
    CONSTRAINT credentials_purpose_check CHECK ((purpose = ANY (ARRAY['publisher'::text, 'pull'::text]))),
    CONSTRAINT credentials_robot_id_check CHECK ((robot_id > 0)),
    CONSTRAINT credentials_state_check CHECK ((state = ANY (ARRAY['issuing'::text, 'active'::text, 'disabled'::text, 'blocked'::text]))),
    CONSTRAINT credentials_version_check CHECK ((version > 0)),
    CONSTRAINT image_credential_active CHECK (((state <> 'active'::text) OR ((generation > 0) AND (robot_id IS NOT NULL) AND (username IS NOT NULL) AND (robot_name IS NOT NULL) AND ((never_expires AND (expires_at IS NULL)) OR ((NOT never_expires) AND (expires_at IS NOT NULL))) AND ((purpose <> 'pull'::text) OR (secret_ciphertext IS NOT NULL))))),
    CONSTRAINT image_credential_cipher_pair CHECK (((secret_ciphertext IS NULL) = (secret_key_id IS NULL))),
    CONSTRAINT image_credential_scope CHECK ((((owner_scope = 'tenant'::text) AND (tenant_id IS NOT NULL) AND (tenant_id <> '00000000-0000-0000-0000-000000000000'::uuid)) OR ((owner_scope = 'platform'::text) AND (tenant_id IS NULL) AND (purpose = 'publisher'::text)))),
    CONSTRAINT image_publisher_no_longterm_secret CHECK (((purpose <> 'publisher'::text) OR (secret_ciphertext IS NULL)))
);

CREATE TABLE image.registrations (
    image_id text NOT NULL,
    space_id uuid NOT NULL,
    owner_scope text NOT NULL,
    tenant_id uuid,
    display_name text NOT NULL,
    description text DEFAULT ''::text NOT NULL,
    repository text NOT NULL,
    source_reference text NOT NULL,
    digest text NOT NULL,
    media_type text NOT NULL,
    platforms jsonb NOT NULL,
    purposes text[] NOT NULL,
    accelerator text DEFAULT 'undeclared'::text NOT NULL,
    version bigint DEFAULT 1 NOT NULL,
    created_by text NOT NULL,
    updated_by text NOT NULL,
    created_at timestamptz DEFAULT clock_timestamp() NOT NULL,
    updated_at timestamptz DEFAULT clock_timestamp() NOT NULL,
    unregistered_at timestamptz,
    CONSTRAINT image_registration_scope CHECK ((((owner_scope = 'tenant'::text) AND (tenant_id IS NOT NULL) AND (tenant_id <> '00000000-0000-0000-0000-000000000000'::uuid)) OR ((owner_scope = 'platform'::text) AND (tenant_id IS NULL)))),
    CONSTRAINT registrations_accelerator_check CHECK ((accelerator = ANY (ARRAY['undeclared'::text, 'none'::text, 'nvidia'::text, 'amd'::text, 'ascend'::text, 'other'::text]))),
    CONSTRAINT registrations_created_by_check CHECK (((char_length(created_by) >= 1) AND (char_length(created_by) <= 128))),
    CONSTRAINT registrations_description_check CHECK ((char_length(description) <= 2000)),
    CONSTRAINT registrations_digest_check CHECK ((digest ~ '^sha256:[0-9a-f]{64}$'::text)),
    CONSTRAINT registrations_display_name_check CHECK (((char_length(display_name) >= 1) AND (char_length(display_name) <= 100))),
    CONSTRAINT registrations_image_id_check CHECK ((image_id ~ '^img_[0-9a-f]{32}$'::text)),
    CONSTRAINT registrations_owner_scope_check CHECK ((owner_scope = ANY (ARRAY['tenant'::text, 'platform'::text]))),
    CONSTRAINT registrations_platforms_check CHECK (((jsonb_typeof(platforms) = 'array'::text) AND ((jsonb_array_length(platforms) >= 1) AND (jsonb_array_length(platforms) <= 32)))),
    CONSTRAINT registrations_purposes_check CHECK ((((cardinality(purposes) >= 1) AND (cardinality(purposes) <= 5)) AND (purposes <@ ARRAY['container'::text, 'development'::text, 'inference'::text, 'finetuning'::text, 'training'::text]) AND (array_position(purposes, NULL::text) IS NULL))),
    CONSTRAINT registrations_repository_check CHECK ((((char_length(repository) >= 1) AND (char_length(repository) <= 128)) AND (repository ~ '^[a-z0-9]+([._-][a-z0-9]+)*$'::text))),
    CONSTRAINT registrations_source_reference_check CHECK (((char_length(source_reference) >= 1) AND (char_length(source_reference) <= 512))),
    CONSTRAINT registrations_updated_by_check CHECK (((char_length(updated_by) >= 1) AND (char_length(updated_by) <= 128))),
    CONSTRAINT registrations_version_check CHECK ((version > 0))
);

CREATE TABLE image.spaces (
    space_id uuid NOT NULL,
    owner_scope text NOT NULL,
    tenant_id uuid,
    installation_id uuid NOT NULL,
    registry_authority text NOT NULL,
    project_name text NOT NULL,
    harbor_project_id bigint,
    state text DEFAULT 'provisioning'::text NOT NULL,
    reason text DEFAULT ''::text NOT NULL,
    version bigint DEFAULT 1 NOT NULL,
    created_at timestamptz DEFAULT clock_timestamp() NOT NULL,
    updated_at timestamptz DEFAULT clock_timestamp() NOT NULL,
    CONSTRAINT image_space_available CHECK (((state <> 'available'::text) OR (harbor_project_id IS NOT NULL))),
    CONSTRAINT image_space_scope CHECK ((((owner_scope = 'tenant'::text) AND (tenant_id IS NOT NULL) AND (tenant_id <> '00000000-0000-0000-0000-000000000000'::uuid)) OR ((owner_scope = 'platform'::text) AND (tenant_id IS NULL)))),
    CONSTRAINT spaces_harbor_project_id_check CHECK ((harbor_project_id > 0)),
    CONSTRAINT spaces_owner_scope_check CHECK ((owner_scope = ANY (ARRAY['tenant'::text, 'platform'::text]))),
    CONSTRAINT spaces_project_name_check CHECK (((char_length(project_name) >= 1) AND (char_length(project_name) <= 48))),
    CONSTRAINT spaces_registry_authority_check CHECK (((char_length(registry_authority) >= 1) AND (char_length(registry_authority) <= 255))),
    CONSTRAINT spaces_state_check CHECK ((state = ANY (ARRAY['provisioning'::text, 'available'::text, 'blocked'::text]))),
    CONSTRAINT spaces_version_check CHECK ((version > 0))
);

ALTER TABLE ONLY image.commands
    ADD CONSTRAINT commands_pkey PRIMARY KEY (command_id);

ALTER TABLE ONLY image.commands
    ADD CONSTRAINT commands_space_id_idempotency_key_key UNIQUE (space_id, idempotency_key);

ALTER TABLE ONLY image.credentials
    ADD CONSTRAINT credentials_pkey PRIMARY KEY (space_id, purpose);

ALTER TABLE ONLY image.registrations
    ADD CONSTRAINT registrations_pkey PRIMARY KEY (image_id);

ALTER TABLE ONLY image.spaces
    ADD CONSTRAINT spaces_pkey PRIMARY KEY (space_id);

ALTER TABLE ONLY image.spaces
    ADD CONSTRAINT spaces_registry_authority_project_name_key UNIQUE (registry_authority, project_name);

ALTER TABLE ONLY image.spaces
    ADD CONSTRAINT spaces_space_id_owner_scope_key UNIQUE (space_id, owner_scope);

ALTER TABLE ONLY image.spaces
    ADD CONSTRAINT spaces_space_id_tenant_id_key UNIQUE (space_id, tenant_id);

CREATE INDEX image_command_secret_expiry ON image.commands USING btree (secret_replay_until) WHERE (secret_ciphertext IS NOT NULL);

CREATE UNIQUE INDEX image_command_single_external_write ON image.commands USING btree (space_id) WHERE ((kind = ANY (ARRAY['enable_space'::text, 'issue_publisher'::text, 'reset_publisher'::text, 'disable_publisher'::text])) AND (state = ANY (ARRAY['pending'::text, 'running'::text, 'retryable'::text, 'blocked'::text])));

CREATE INDEX image_credential_tenant ON image.credentials USING btree (tenant_id, purpose) WHERE (owner_scope = 'tenant'::text);

CREATE UNIQUE INDEX image_registration_active_digest ON image.registrations USING btree (space_id, repository, digest) WHERE (unregistered_at IS NULL);

CREATE INDEX image_registration_platform_page ON image.registrations USING btree (created_at DESC, image_id DESC) WHERE ((owner_scope = 'platform'::text) AND (unregistered_at IS NULL));

CREATE INDEX image_registration_tenant_page ON image.registrations USING btree (tenant_id, created_at DESC, image_id DESC) WHERE ((owner_scope = 'tenant'::text) AND (unregistered_at IS NULL));

CREATE UNIQUE INDEX image_space_harbor_id ON image.spaces USING btree (registry_authority, harbor_project_id) WHERE (harbor_project_id IS NOT NULL);

CREATE UNIQUE INDEX image_space_one_per_tenant ON image.spaces USING btree (tenant_id) WHERE (owner_scope = 'tenant'::text);

CREATE UNIQUE INDEX image_space_one_platform ON image.spaces USING btree (owner_scope) WHERE (owner_scope = 'platform'::text);

ALTER TABLE ONLY image.commands
    ADD CONSTRAINT commands_space_id_owner_scope_fkey FOREIGN KEY (space_id, owner_scope) REFERENCES image.spaces(space_id, owner_scope);

ALTER TABLE ONLY image.commands
    ADD CONSTRAINT commands_space_id_tenant_id_fkey FOREIGN KEY (space_id, tenant_id) REFERENCES image.spaces(space_id, tenant_id);

ALTER TABLE ONLY image.credentials
    ADD CONSTRAINT credentials_space_id_owner_scope_fkey FOREIGN KEY (space_id, owner_scope) REFERENCES image.spaces(space_id, owner_scope);

ALTER TABLE ONLY image.credentials
    ADD CONSTRAINT credentials_space_id_tenant_id_fkey FOREIGN KEY (space_id, tenant_id) REFERENCES image.spaces(space_id, tenant_id);

ALTER TABLE ONLY image.registrations
    ADD CONSTRAINT registrations_space_id_owner_scope_fkey FOREIGN KEY (space_id, owner_scope) REFERENCES image.spaces(space_id, owner_scope);

ALTER TABLE ONLY image.registrations
    ADD CONSTRAINT registrations_space_id_tenant_id_fkey FOREIGN KEY (space_id, tenant_id) REFERENCES image.spaces(space_id, tenant_id);
