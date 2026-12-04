-- Abe Store kitten foods from original Shenmue (Squid Legs & Salami).
INSERT INTO item_definitions (key, name, description, category, max_stack, usable)
VALUES
  ('kitten_squid_legs', 'Squid Legs', 'Dried squid legs from Abe Store, suitable for the kitten.', 'key_item', 255, false),
  ('kitten_salami', 'Salami', 'Salami from Abe Store, suitable for the kitten.', 'key_item', 255, false)
ON CONFLICT (key) DO NOTHING;
