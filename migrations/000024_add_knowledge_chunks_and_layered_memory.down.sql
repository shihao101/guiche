ALTER TABLE knowledge_chunks
    DROP CONSTRAINT IF EXISTS knowledge_chunks_source_id_project_id_fkey,
    DROP CONSTRAINT IF EXISTS knowledge_chunks_document_id_project_id_fkey;
ALTER TABLE knowledge_documents
    DROP CONSTRAINT IF EXISTS fk_knowledge_documents_source_scope,
    DROP CONSTRAINT IF EXISTS uq_knowledge_documents_id_project;
ALTER TABLE knowledge_sources
    DROP CONSTRAINT IF EXISTS uq_knowledge_sources_id_project;
DROP TABLE IF EXISTS memory_retrieval_logs;
DROP TABLE IF EXISTS memory_summaries;
DROP TABLE IF EXISTS memory_access_logs;
DROP TABLE IF EXISTS memory_relationships;
DROP TABLE IF EXISTS memory_candidates;
DROP TABLE IF EXISTS memory_versions;
DROP TABLE IF EXISTS memory_records;
DROP TABLE IF EXISTS knowledge_relationships;
DROP TABLE IF EXISTS knowledge_references;
DROP TABLE IF EXISTS knowledge_reviews;
DROP TABLE IF EXISTS knowledge_chunks;
DROP TABLE IF EXISTS knowledge_source_versions;
ALTER TABLE knowledge_documents
    DROP CONSTRAINT IF EXISTS chk_knowledge_document_trust,
    DROP COLUMN IF EXISTS project_id,
    DROP COLUMN IF EXISTS source_version,
    DROP COLUMN IF EXISTS language;
ALTER TABLE knowledge_sources
    DROP CONSTRAINT IF EXISTS chk_knowledge_source_scope,
    DROP CONSTRAINT IF EXISTS chk_knowledge_source_trust,
    DROP COLUMN IF EXISTS scope_type,
    DROP COLUMN IF EXISTS owner_user_id,
    DROP COLUMN IF EXISTS project_id,
    DROP COLUMN IF EXISTS source_version,
    DROP COLUMN IF EXISTS content_hash,
    ADD CONSTRAINT knowledge_sources_trust_level_check
        CHECK (trust_level IN ('T1', 'T2', 'T3', 'T4'));
ALTER TABLE knowledge_documents
    ADD CONSTRAINT knowledge_documents_trust_level_check
        CHECK (trust_level IN ('T1', 'T2', 'T3', 'T4'));
