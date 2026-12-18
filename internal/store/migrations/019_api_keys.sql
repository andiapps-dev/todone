-- Connection codes become API keys: each has scopes (what it may do) and the first characters of its secret,
-- shown in the list so keys can be told apart. Every existing code keeps exactly what it could do: capture.
ALTER TABLE api_tokens
  ADD COLUMN scopes text[] NOT NULL DEFAULT '{capture}',
  ADD COLUMN prefix text NOT NULL DEFAULT '';
