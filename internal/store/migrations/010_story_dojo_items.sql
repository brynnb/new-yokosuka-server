-- Personal quest possessions use the ordinary authoritative inventory.
-- No vending, use-item, stack or shared-world ownership side effects.
INSERT INTO item_definitions (key,name,description,category,max_stack,usable)
VALUES
  ('mysterious_key','Mysterious Key','A small key found in the gray case in Iwao Hazuki''s room.','key_item',1,false),
  ('dojo_sword','Hazuki Sword','The sword unlocked in the Hazuki dojo; retained here as personal access for the mirror puzzle.','key_item',1,false);
