-- Deletions become a recycle bin: a deleted record keeps its row, its
-- collections and its tags, and only marks the moment it was deleted. The
-- original file is never touched, as before.
ALTER TABLE resources ADD COLUMN deleted_at INTEGER;
CREATE INDEX idx_resources_deleted_at ON resources(deleted_at);
