-- Version 7: sessions.id holds the SHA-256 of the cookie value, not the value
-- itself, so a copy of the database can't be replayed as a cookie. Sessions
-- from before hold raw values and are dropped: everyone signs in again once.

DELETE FROM sessions;
