package protocol

const (
	TypeRaffleDraw   = "raffle_draw"
	TypeRaffleResult = "raffle_result"
	TypeSlotSpin     = "slot_spin"
	TypeSlotResult   = "slot_result"
)

type RaffleDrawRequest struct {
	Header
	RequestID     string `json:"requestId"`
	StoreID       string `json:"storeId"`
	Holiday       bool   `json:"holiday,omitempty"`
	PreferredKey  string `json:"preferredKey,omitempty"`
	UseWinningCan bool   `json:"useWinningCan,omitempty"`
}

type RafflePrize struct {
	Key          string `json:"key"`
	Name         string `json:"name"`
	ResourceCode string `json:"resourceCode,omitempty"`
	Model        string `json:"model,omitempty"`
}

type RaffleResult struct {
	Header
	RequestID      string        `json:"requestId"`
	StoreID        string        `json:"storeId"`
	WorldID        string        `json:"worldId,omitempty"`
	Outcome        string        `json:"outcome"`
	Message        string        `json:"message"`
	Rank           int           `json:"rank,omitempty"`
	Label          string        `json:"label,omitempty"`
	Category       string        `json:"category,omitempty"`
	Won            bool          `json:"won"`
	Holiday        bool          `json:"holiday,omitempty"`
	UsedWinningCan bool          `json:"usedWinningCan,omitempty"`
	PlayerChoice   bool          `json:"playerChoice,omitempty"`
	Prize          *RafflePrize  `json:"prize,omitempty"`
	Choices        []RafflePrize `json:"choices,omitempty"`
}

type SlotSpinRequest struct {
	Header
	RequestID    string `json:"requestId"`
	MachineID    string `json:"machineId,omitempty"`
	Level        int    `json:"level"`
	LinesPlayed  int    `json:"linesPlayed"`
	StakePerLine int    `json:"stakePerLine"`
}

type SlotLineWin struct {
	Line       int    `json:"line"`
	Name       string `json:"name"`
	Symbols    [3]int `json:"symbols"`
	ComboCode  int    `json:"comboCode"`
	Multiplier int    `json:"multiplier"`
	Payout     int    `json:"payout"`
	IsJackpot  bool   `json:"isJackpot"`
}

type SlotJackpotPrize struct {
	Key          string `json:"key"`
	Name         string `json:"name"`
	ResourceCode string `json:"resourceCode,omitempty"`
	Model        string `json:"model,omitempty"`
}

type SlotResult struct {
	Header
	RequestID       string            `json:"requestId"`
	MachineID       string            `json:"machineId,omitempty"`
	Outcome         string            `json:"outcome"`
	Message         string            `json:"message"`
	Level           int               `json:"level"`
	LinesPlayed     int               `json:"linesPlayed"`
	StakePerLine    int               `json:"stakePerLine"`
	TotalBet        int               `json:"totalBet"`
	StopIndices     [3]int            `json:"stopIndices"`
	Window          [3][3]int         `json:"window"`
	LineWins        []SlotLineWin     `json:"lineWins,omitempty"`
	TotalMultiplier int               `json:"totalMultiplier"`
	TotalPayout     int               `json:"totalPayout"`
	Jackpot         bool              `json:"jackpot"`
	JackpotPrize    *SlotJackpotPrize `json:"jackpotPrize,omitempty"`
}
