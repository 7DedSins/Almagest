-- Almagest sends no mail. It is shown to its owner and nothing else.
ALTER TABLE users ADD COLUMN email TEXT NOT NULL DEFAULT '';
