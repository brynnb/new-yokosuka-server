-- Personal story possessions use the existing authoritative inventory. They
-- are non-usable and non-stackable, and cannot be bought through vending APIs.
INSERT INTO item_definitions (key,name,description,category,max_stack,usable)
VALUES ('chinese_letter','Chinese Letter','A mysterious letter addressed to Iwao Hazuki, handed to Ryo by Ine-san.','key_item',1,false);
