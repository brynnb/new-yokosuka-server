-- Personal Story discoveries use the existing atomic inventory settlement.
INSERT INTO item_definitions (key,name,description,category,max_stack,usable)
VALUES
  ('basement_axe','Basement Axe','An axe found near the entrance to the Hazuki basement.','key_item',1,false),
  ('phoenix_mirror','Phoenix Mirror','The stone mirror recovered from the hidden wall beneath the Hazuki dojo.','key_item',1,false);
