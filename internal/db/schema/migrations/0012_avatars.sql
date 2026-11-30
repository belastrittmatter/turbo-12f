-- Profile identity (internal/access, internal/ui): a person's avatar. Empty means the initials the app draws; otherwise
-- "preset:<name>" (a generated avatar the app draws) or "blob:<sha256>" (an uploaded picture, stored once in the
-- blob store as a 256x256 PNG). A team's icon is kept the same way in its workspaces.doc.
ALTER TABLE users ADD COLUMN avatar text NOT NULL DEFAULT '';
