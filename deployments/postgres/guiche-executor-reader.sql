-- Run as the database owner/admin after the Guiche schema exists.
-- Set the LOGIN password out-of-band (for example with psql's \\password command
-- or the deployment secret manager). Do not place a password in this file.
CREATE ROLE guiche_executor_reader LOGIN;

GRANT CONNECT ON DATABASE guiche TO guiche_executor_reader;
GRANT USAGE ON SCHEMA public TO guiche_executor_reader;
GRANT SELECT ON ALL TABLES IN SCHEMA public TO guiche_executor_reader;

-- Replace guiche_migrator with the role that owns and creates Guiche tables.
-- This grants read access to future tables without granting writes or DDL.
ALTER DEFAULT PRIVILEGES FOR ROLE guiche_migrator IN SCHEMA public
    GRANT SELECT ON TABLES TO guiche_executor_reader;
