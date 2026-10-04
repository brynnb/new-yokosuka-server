package dialoguestate

import (
	"fmt"
	"strconv"
	"strings"
)

// ValueAddress extends the existing native-value script vocabulary without
// pretending the 0x01c7 saved parameter buffer is an original numbered bank.
// "2:832" is a bank bit; "01c7:2" is one byte in the original saved buffer.
type ValueAddress struct {
	bank      BankAddress
	parameter *int
}

func ParseValueAddress(text string) (ValueAddress, error) {
	if offset, ok := strings.CutPrefix(text, "01c7:"); ok {
		index, err := strconv.Atoi(offset)
		if err != nil || strconv.Itoa(index) != offset || index < 0 || index >= SceneParametersByteLength {
			return ValueAddress{}, fmt.Errorf("invalid native scene parameter address %q", text)
		}
		return ValueAddress{parameter: &index}, nil
	}
	bank, err := ParseBankAddress(text)
	return ValueAddress{bank: bank}, err
}

func (address ValueAddress) ValidateValue(value int64) error {
	if address.parameter == nil {
		return address.bank.ValidateValue(value)
	}
	if value < 0 || value > 255 {
		return fmt.Errorf("native scene parameter value must be in 0..255")
	}
	return nil
}

func (address ValueAddress) Read(snapshot Snapshot) (int64, error) {
	if address.parameter == nil {
		return snapshot.State.Banks.Read(address.bank)
	}
	if len(snapshot.GameState.SceneParameters) != SceneParametersByteLength {
		return 0, fmt.Errorf("native scene parameter buffer is unavailable")
	}
	return int64(snapshot.GameState.SceneParameters[*address.parameter]), nil
}

func (address ValueAddress) Write(snapshot *Snapshot, value int64) error {
	if err := address.ValidateValue(value); err != nil {
		return err
	}
	if address.parameter == nil {
		return snapshot.State.Banks.Write(address.bank, value)
	}
	if len(snapshot.GameState.SceneParameters) != SceneParametersByteLength {
		return fmt.Errorf("native scene parameter buffer is unavailable")
	}
	snapshot.GameState.SceneParameters[*address.parameter] = byte(value)
	return nil
}
