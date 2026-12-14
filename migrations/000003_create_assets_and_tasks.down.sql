-- Development and isolated test databases only.
DROP TABLE IF EXISTS task_leases;
DROP TABLE IF EXISTS task_budgets;
DROP TABLE IF EXISTS task_dependencies;
DROP TABLE IF EXISTS tasks;
DROP INDEX IF EXISTS uq_commands_idempotency;
DROP TABLE IF EXISTS commands;
DROP TABLE IF EXISTS asset_relations;
DROP TABLE IF EXISTS assets;
