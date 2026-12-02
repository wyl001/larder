CREATE TABLE resources (
    id TEXT PRIMARY KEY NOT NULL,
    type TEXT NOT NULL CHECK (type IN ('FILE', 'FOLDER', 'URL', 'GIT_REPO', 'IMAGE', 'VIDEO')),
    name TEXT NOT NULL,
    uri TEXT NOT NULL,
    source_platform TEXT NOT NULL,
    reference_key TEXT NOT NULL UNIQUE,
    description TEXT NOT NULL DEFAULT '',
    metadata TEXT NOT NULL DEFAULT '{}',
    search_text TEXT NOT NULL DEFAULT '',
    status TEXT NOT NULL DEFAULT 'UNKNOWN' CHECK (status IN ('UNKNOWN', 'ACTIVE', 'MISSING', 'UNAVAILABLE')),
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL,
    last_opened_at INTEGER,
    last_checked_at INTEGER
);

CREATE TABLE collections (
    id TEXT PRIMARY KEY NOT NULL,
    name TEXT NOT NULL,
    parent_id TEXT REFERENCES collections(id) ON DELETE RESTRICT,
    created_at INTEGER NOT NULL,
    CHECK (parent_id IS NULL OR parent_id <> id)
);

CREATE TABLE tags (
    id TEXT PRIMARY KEY NOT NULL,
    name TEXT NOT NULL UNIQUE
);

CREATE TABLE resource_collections (
    resource_id TEXT NOT NULL REFERENCES resources(id) ON DELETE CASCADE,
    collection_id TEXT NOT NULL REFERENCES collections(id) ON DELETE CASCADE,
    PRIMARY KEY (resource_id, collection_id)
);

CREATE TABLE resource_tags (
    resource_id TEXT NOT NULL REFERENCES resources(id) ON DELETE CASCADE,
    tag_id TEXT NOT NULL REFERENCES tags(id) ON DELETE CASCADE,
    PRIMARY KEY (resource_id, tag_id)
);

CREATE INDEX idx_resources_type ON resources(type);
CREATE INDEX idx_resources_created_at ON resources(created_at, id);
CREATE INDEX idx_resources_last_opened_at ON resources(last_opened_at);
CREATE INDEX idx_collections_parent_id ON collections(parent_id);
CREATE INDEX idx_resource_collections_collection_id ON resource_collections(collection_id, resource_id);
CREATE INDEX idx_resource_tags_tag_id ON resource_tags(tag_id, resource_id);
