-- Where things shared to ToDone go: a default list, and whether to ask each time. One setting for the whole
-- person, so the phone's share sheet and the browser extension behave the same. Kept in the person's settings
-- row; a list that is later deleted simply leaves it unset.
ALTER TABLE user_settings ADD COLUMN share_list uuid REFERENCES lists(id) ON DELETE SET NULL;
ALTER TABLE user_settings ADD COLUMN share_ask boolean NOT NULL DEFAULT false;
