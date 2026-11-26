-- JOMO and Tomato Mart provide the same native food items.
UPDATE item_definitions SET max_stack = 255, description = 'Milk for the kitten.'
WHERE key = 'kitten_milk';
UPDATE item_definitions SET max_stack = 255, description = 'Dried fish for the kitten.'
WHERE key = 'kitten_dried_fish';
INSERT INTO item_definitions (key, name, description, category, max_stack, usable)
VALUES
  ('kitten_sliced_fish', 'Sliced Fish', 'Fresh sliced fish for the kitten.', 'key_item', 255, false),
  ('kitten_canned_tuna', 'Canned Tuna', 'Canned tuna for the kitten.', 'key_item', 255, false);
