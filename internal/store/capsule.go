package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/brynnb/new-yokosuka-server/internal/capsule"
)

type CapsulePurchase struct {
	RequestID string
	MachineID string
	ItemKey   string
	Price     int64
	Yen       int64
	Inventory []InventoryItem
}

// The authenticated caller supplies a server-side selector and price. Lock the
// character BEFORE looking up the receipt: simultaneous retries must return
// the original toy without debiting/granting twice or rerolling it.
func (s *Store) PurchaseCapsule(ctx context.Context, characterID int64, requestID, machineID string, selectItem capsule.Selector, price int64) (CapsulePurchase, error) {
	p := CapsulePurchase{RequestID: requestID, MachineID: machineID, Price: price}
	if characterID <= 0 || requestID == "" || machineID == "" || selectItem == nil || price <= 0 {
		return p, errors.New("invalid capsule purchase")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return p, err
	}
	defer tx.Rollback()
	if err = tx.QueryRowContext(ctx, `SELECT yen FROM characters WHERE id=$1 AND deleted_at IS NULL FOR UPDATE`, characterID).Scan(&p.Yen); err != nil {
		return p, err
	}
	var previousMachine string
	err = tx.QueryRowContext(ctx, `SELECT machine_id, item_key, price FROM capsule_purchases WHERE character_id=$1 AND request_id=$2`, characterID, requestID).Scan(&previousMachine, &p.ItemKey, &p.Price)
	if err == nil {
		if previousMachine != machineID {
			return p, ErrDuplicateEvent
		}
	} else if !errors.Is(err, sql.ErrNoRows) {
		return p, err
	} else {
		if p.Yen < price {
			return p, ErrInsufficient
		}
		inventory, err := inventoryWithQuerier(ctx, tx, characterID)
		if err != nil {
			return p, err
		}
		owned := make(map[string]int, len(inventory))
		for _, item := range inventory {
			owned[item.Key] = item.Quantity
		}
		itemKey, err := selectItem(owned)
		if err != nil {
			return p, err
		}
		p.ItemKey = itemKey
		var quantity int
		err = tx.QueryRowContext(ctx, `
            INSERT INTO character_inventory (character_id, item_key, quantity)
            SELECT $1, key, 1 FROM item_definitions WHERE key=$2 AND category='capsule_toy'
            ON CONFLICT (character_id, item_key) DO UPDATE
            SET quantity=character_inventory.quantity+1, updated_at=now()
            WHERE character_inventory.quantity < (SELECT max_stack FROM item_definitions WHERE key=$2)
            RETURNING quantity`, characterID, itemKey).Scan(&quantity)
		if errors.Is(err, sql.ErrNoRows) {
			return p, ErrInsufficient
		}
		if err != nil {
			return p, fmt.Errorf("grant capsule: %w", err)
		}
		p.Yen -= price
		if _, err = tx.ExecContext(ctx, `UPDATE characters SET yen=$2, updated_at=now() WHERE id=$1`, characterID, p.Yen); err != nil {
			return p, err
		}
		if _, err = tx.ExecContext(ctx, `INSERT INTO capsule_purchases (character_id, request_id, machine_id, item_key, price) VALUES ($1,$2,$3,$4,$5)`, characterID, requestID, machineID, itemKey, price); err != nil {
			return p, err
		}
		if err = recordEconomyEvent(ctx, tx, characterID, "capsule:"+requestID, "capsule_purchase", itemKey, 1, -price, "capsule machine "+machineID); err != nil {
			return p, err
		}
	}
	p.Inventory, err = inventoryWithQuerier(ctx, tx, characterID)
	if err != nil {
		return p, err
	}
	return p, tx.Commit()
}
