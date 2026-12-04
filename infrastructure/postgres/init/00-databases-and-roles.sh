#!/usr/bin/env sh
set -eu

create_database_and_role() {
  database_name="$1"
  role_name="$2"
  role_password="$3"

  psql --username "$POSTGRES_USER" --dbname postgres --set ON_ERROR_STOP=1 \
    --set database_name="$database_name" \
    --set role_name="$role_name" \
    --set role_password="$role_password" <<'SQL'
SELECT format('CREATE ROLE %I LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOINHERIT PASSWORD %L', :'role_name', :'role_password')
WHERE NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = :'role_name')
\gexec
SELECT format('CREATE DATABASE %I OWNER %I', :'database_name', :'role_name')
WHERE NOT EXISTS (SELECT 1 FROM pg_database WHERE datname = :'database_name')
\gexec
SQL
}

create_database_and_role "$APP_DB_NAME" "$APP_DB_USER" "$APP_DB_PASSWORD"
create_database_and_role "$KEYCLOAK_DB_NAME" "$KEYCLOAK_DB_USER" "$KEYCLOAK_DB_PASSWORD"
create_database_and_role "$LITELLM_DB_NAME" "$LITELLM_DB_USER" "$LITELLM_DB_PASSWORD"

psql --username "$POSTGRES_USER" --dbname "$APP_DB_NAME" --set ON_ERROR_STOP=1 <<'SQL'
CREATE EXTENSION IF NOT EXISTS vector;
REVOKE CREATE ON SCHEMA public FROM PUBLIC;
GRANT USAGE ON SCHEMA public TO bear_lore_runtime;
SQL
