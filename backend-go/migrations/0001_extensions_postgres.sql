-- PostgreSQL extensions used by OpenForum.
-- pgcrypto: gen_random_uuid() for public ids generated in SQL.
-- pg_trgm:  fast fuzzy search fallback when no tsvector column is used.
CREATE EXTENSION IF NOT EXISTS pgcrypto;
CREATE EXTENSION IF NOT EXISTS pg_trgm;
