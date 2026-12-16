ALTER TABLE image.registrations
    DROP CONSTRAINT registrations_purposes_check,
    ADD CONSTRAINT registrations_purposes_check CHECK (
        cardinality(purposes) BETWEEN 1 AND 6
        AND purposes <@ ARRAY['container', 'development', 'inference', 'finetuning', 'training', 'sandbox']::text[]
        AND array_position(purposes, NULL::text) IS NULL
    );
