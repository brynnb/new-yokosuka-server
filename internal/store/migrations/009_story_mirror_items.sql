-- Durable Story possessions share the authoritative inventory, not a separate
-- client quest bag. They cannot be bought or consumed through vending APIs.
INSERT INTO item_definitions (key,name,description,category,max_stack,usable)
VALUES ('sword_handguard','Sword Handguard','The Hazuki family sword handguard, kept safe by Keizo Oishi at Bunkado Antiques.','key_item',1,false);
