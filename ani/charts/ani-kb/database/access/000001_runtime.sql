CREATE EXTENSION IF NOT EXISTS pg_trgm;
CREATE SCHEMA IF NOT EXISTS atlas_kb AUTHORIZATION ani_migrator;
REVOKE ALL ON DATABASE ani_kb FROM PUBLIC;
GRANT CONNECT ON DATABASE ani_kb TO ani_app_user, ani_migrator, ani_kb_migrator;
GRANT ALL PRIVILEGES ON DATABASE ani_kb TO ani_migrator;
GRANT USAGE, CREATE ON SCHEMA public TO ani_migrator;
GRANT USAGE ON SCHEMA public TO ani_app, ani_app_user;
GRANT ALL PRIVILEGES ON SCHEMA atlas_kb TO ani_migrator;
