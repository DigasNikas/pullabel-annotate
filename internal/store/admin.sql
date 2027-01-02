-- How whoever runs the server gets to the admin page: a link that works once,
-- and the session it turns into. id is the SHA-256 of the link's token, then of
-- the cookie's value. They're no forge's, so there's no forge_id.
CREATE TABLE admin_sessions (
    id         TEXT PRIMARY KEY,
    link       INTEGER NOT NULL, -- 1 until it's opened
    expires_at TEXT NOT NULL
);
