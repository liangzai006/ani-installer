-- Source: migrations/0040_platform_operation_reason_message.sql.

ALTER TABLE network_platform_operations
 ADD COLUMN reason_message text NOT NULL DEFAULT '';
