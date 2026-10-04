package dialoguestate

import (
	"fmt"
	"strconv"
	"strings"
)

// BankAddress is an original bank/index pair, not a named MMO story flag.
// Banks 2 and 3 are least-significant-bit-first bitfields; bank 4 stores bytes.
// Layout provenance: client tools/evidence/dialogue-predicate-values.json.
type BankAddress struct {
	Bank  int
	Index int
}

// ParseBankAddress accepts only the canonical decimal form, e.g. "2:832".
// Stable addresses let compiler dependencies and runtime access use one key.
func ParseBankAddress(value string) (BankAddress, error) {
	bank, index, ok := strings.Cut(value, ":")
	b, errBank := strconv.Atoi(bank)
	i, errIndex := strconv.Atoi(index)
	address := BankAddress{Bank: b, Index: i}
	if !ok || errBank != nil || errIndex != nil || value != fmt.Sprintf("%d:%d", b, i) {
		return BankAddress{}, fmt.Errorf("invalid native bank address %q", value)
	}
	if _, _, err := address.layout(); err != nil {
		return BankAddress{}, err
	}
	return address, nil
}

func (address BankAddress) layout() (length, maximum int, err error) {
	switch address.Bank {
	case 2:
		length, maximum = StoryBank2ByteLength, 1
	case 3:
		length, maximum = StoryBank3ByteLength, 1
	case 4:
		length, maximum = StoryBank4ByteLength, 255
	default:
		return 0, 0, fmt.Errorf("unsupported native bank %d", address.Bank)
	}
	capacity := length
	if maximum == 1 {
		capacity *= 8
	}
	if address.Index < 0 || address.Index >= capacity {
		return 0, 0, fmt.Errorf("native bank %d index %d is outside 0..%d", address.Bank, address.Index, capacity-1)
	}
	return length, maximum, nil
}

// ValidateValue rejects truncation/coercion at the authoring and server boundary.
func (address BankAddress) ValidateValue(value int64) error {
	_, maximum, err := address.layout()
	if err != nil {
		return err
	}
	if value < 0 || value > int64(maximum) {
		return fmt.Errorf("native bank %d value must be in 0..%d", address.Bank, maximum)
	}
	return nil
}

func (banks StoryBanks) bytes(address BankAddress) ([]byte, error) {
	length, _, err := address.layout()
	if err != nil {
		return nil, err
	}
	var bytes []byte
	switch address.Bank {
	case 2:
		bytes = banks.Bank2
	case 3:
		bytes = banks.Bank3
	case 4:
		bytes = banks.Bank4
	}
	if len(bytes) != length {
		return nil, fmt.Errorf("native bank %d has %d bytes; expected %d", address.Bank, len(bytes), length)
	}
	return bytes, nil
}

func (banks StoryBanks) Read(address BankAddress) (int64, error) {
	bytes, err := banks.bytes(address)
	if err != nil {
		return 0, err
	}
	if address.Bank == 4 {
		return int64(bytes[address.Index]), nil
	}
	return int64((bytes[address.Index/8] >> (address.Index % 8)) & 1), nil
}

func (banks StoryBanks) Write(address BankAddress, value int64) error {
	if err := address.ValidateValue(value); err != nil {
		return err
	}
	bytes, err := banks.bytes(address)
	if err != nil {
		return err
	}
	if address.Bank == 4 {
		bytes[address.Index] = byte(value)
	} else {
		mask := byte(1 << (address.Index % 8))
		bytes[address.Index/8] = (bytes[address.Index/8] &^ mask) | byte(value)*mask
	}
	return nil
}

// Clone isolates staged execution and returned receipts from the saved snapshot.
func (snapshot Snapshot) Clone() Snapshot {
	result := snapshot
	result.State.Banks.Bank2 = append([]byte(nil), snapshot.State.Banks.Bank2...)
	result.State.Banks.Bank3 = append([]byte(nil), snapshot.State.Banks.Bank3...)
	result.State.Banks.Bank4 = append([]byte(nil), snapshot.State.Banks.Bank4...)
	result.Progress = append([]byte(nil), snapshot.Progress...)
	result.GameState.ScriptBits = append([]byte(nil), snapshot.GameState.ScriptBits...)
	result.GameState.SceneParameters = append([]byte(nil), snapshot.GameState.SceneParameters...)
	if snapshot.GameState.ActorBytes != nil {
		result.GameState.ActorBytes = make(map[string]uint8, len(snapshot.GameState.ActorBytes))
		for key, value := range snapshot.GameState.ActorBytes {
			result.GameState.ActorBytes[key] = value
		}
	}
	result.ProgressIndices.DynamicIdentities = clonePointers(snapshot.ProgressIndices.DynamicIdentities)
	result.Random.History = clonePointers(snapshot.Random.History)
	return result
}

func clonePointers[T any](input []*T) []*T {
	if input == nil {
		return nil
	}
	result := make([]*T, len(input))
	for index, pointer := range input {
		if pointer != nil {
			value := *pointer
			result[index] = &value
		}
	}
	return result
}
