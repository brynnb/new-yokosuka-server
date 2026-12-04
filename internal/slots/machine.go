package slots

import (
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
)

//go:embed manifest.json
var manifestJSON []byte

func RawManifestJSON() []byte { return manifestJSON }

const (
	SymbolBlank    = 0
	SymbolCherry   = 1
	SymbolBar      = 2
	SymbolSuperBar = 3
	SymbolGreen7   = 4
	SymbolRed7     = 5
)

type TokenExchange struct {
	YenPerUnit          int `json:"yenPerUnit"`
	TokensPerUnit       int `json:"tokensPerUnit"`
	MaxUnitsPerPurchase int `json:"maxUnitsPerPurchase"`
}

type Symbol struct {
	ID   int    `json:"id"`
	Key  string `json:"key"`
	Name string `json:"name"`
}

type Payline struct {
	Line int    `json:"line"`
	Name string `json:"name"`
	Rows [3]int `json:"rows"`
}

type LevelTable struct {
	Level       int       `json:"level"`
	TableOffset string    `json:"tableOffset"`
	ReelStops   [3][66]int `json:"reelStops"`
}

type CertificateMilestone struct {
	Tokens int    `json:"tokens"`
	Key    string `json:"key"`
	Name   string `json:"name"`
}

type JackpotPrize struct {
	NativeCollectionID int    `json:"nativeCollectionId"`
	Key                string `json:"key"`
	Name               string `json:"name"`
	ResourceCode       string `json:"resourceCode,omitempty"`
	Model              string `json:"model,omitempty"`
}

type Manifest struct {
	Schema                string                 `json:"schema"`
	SourceGame            string                 `json:"sourceGame"`
	TokenExchange         TokenExchange          `json:"tokenExchange"`
	Stakes                []int                  `json:"stakes"`
	MaxLines              int                    `json:"maxLines"`
	Symbols               []Symbol               `json:"symbols"`
	Paylines              []Payline              `json:"paylines"`
	ReelStrips            [3][28]int             `json:"reelStrips"`
	ComboTable            [18]int                `json:"comboTable"`
	PayoutTable           [25]int                `json:"payoutTable"`
	Levels                []LevelTable           `json:"levels"`
	CertificateMilestones []CertificateMilestone `json:"certificateMilestones"`
	JackpotPrizes         []JackpotPrize         `json:"jackpotPrizes"`
}

type LineWin struct {
	Line       int    `json:"line"`
	Name       string `json:"name"`
	Symbols    [3]int `json:"symbols"`
	ComboCode  int    `json:"comboCode"`
	Multiplier int    `json:"multiplier"`
	Payout     int    `json:"payout"`
	IsJackpot  bool   `json:"isJackpot"`
}

type SpinResult struct {
	Level           int          `json:"level"`
	LinesPlayed     int          `json:"linesPlayed"`
	StakePerLine    int          `json:"stakePerLine"`
	TotalBet        int          `json:"totalBet"`
	StopIndices     [3]int       `json:"stopIndices"`
	Window          [3][3]int    `json:"window"` // [reel][row] where row 0=top, 1=middle, 2=bottom
	LineWins        []LineWin    `json:"lineWins"`
	TotalMultiplier int          `json:"totalMultiplier"`
	TotalPayout     int          `json:"totalPayout"`
	Jackpot         bool         `json:"jackpot"`
	JackpotPrize    *JackpotPrize `json:"jackpotPrize,omitempty"`
}

type Machine struct {
	manifest   Manifest
	comboIndex map[int]int
	validStake map[int]bool
}

func Load() (*Machine, error) {
	var m Manifest
	if err := json.Unmarshal(manifestJSON, &m); err != nil {
		return nil, fmt.Errorf("decode slots manifest: %w", err)
	}
	if m.Schema != "new-yokosuka-slots-manifest-v1" {
		return nil, fmt.Errorf("unsupported slots schema %q", m.Schema)
	}
	if m.MaxLines != 5 || len(m.Paylines) != 5 || len(m.Levels) != 6 {
		return nil, errors.New("incomplete slots manifest tables")
	}
	comboIndex := make(map[int]int, 16)
	for i := 1; i <= 16; i++ {
		if m.ComboTable[i] != 0 {
			comboIndex[m.ComboTable[i]] = i
		}
	}
	validStake := make(map[int]bool, len(m.Stakes))
	for _, s := range m.Stakes {
		if s > 0 {
			validStake[s] = true
		}
	}
	return &Machine{
		manifest:   m,
		comboIndex: comboIndex,
		validStake: validStake,
	}, nil
}

func MustLoad() *Machine {
	m, err := Load()
	if err != nil {
		panic(err)
	}
	return m
}

func (m *Machine) Manifest() Manifest {
	return m.manifest
}

func (m *Machine) ValidStake(stake int) bool {
	return m.validStake[stake]
}

// LineMultiplier reproduces DSLT/MAPINFO.BIN 0x24798..0x24a04 for a single line.
func (m *Machine) LineMultiplier(s0, s1, s2, lineNum int) (multiplier int, comboCode int, isJackpot bool) {
	code := s0*100 + s1*10 + s2
	idx := m.comboIndex[code]
	if code >= 100 && code <= 199 {
		idx = 18
	}
	if code >= 110 && code <= 119 {
		idx = 19
	}
	if code == 111 {
		idx = 1
	}
	if code == 555 && lineNum >= 1 && lineNum <= 5 {
		idx = 19 + lineNum
		isJackpot = true
	}
	return m.manifest.PayoutTable[idx], code, isJackpot
}

// EvaluateStops evaluates the 3x3 visible reel window for exact physical stop
// indices [0..21] across linesPlayed [1..5] and stakePerLine.
func (m *Machine) EvaluateStops(
	level int,
	stops [3]int,
	linesPlayed int,
	stakePerLine int,
) (SpinResult, error) {
	if level < 0 || level >= len(m.manifest.Levels) {
		return SpinResult{}, fmt.Errorf("invalid slot level %d", level)
	}
	if linesPlayed < 1 || linesPlayed > m.manifest.MaxLines {
		return SpinResult{}, fmt.Errorf("invalid lines played %d", linesPlayed)
	}
	if !m.validStake[stakePerLine] {
		return SpinResult{}, fmt.Errorf("invalid stake per line %d", stakePerLine)
	}
	var window [3][3]int
	for reel := 0; reel < 3; reel++ {
		stop := stops[reel]
		if stop < 0 || stop+2 >= len(m.manifest.ReelStrips[reel]) {
			return SpinResult{}, fmt.Errorf("invalid stop index %d on reel %d", stop, reel)
		}
		for row := 0; row < 3; row++ {
			window[reel][row] = m.manifest.ReelStrips[reel][stop+row]
		}
	}

	res := SpinResult{
		Level:        level,
		LinesPlayed:  linesPlayed,
		StakePerLine: stakePerLine,
		TotalBet:     linesPlayed * stakePerLine,
		StopIndices:  stops,
		Window:       window,
	}

	for i := 0; i < linesPlayed; i++ {
		pl := m.manifest.Paylines[i]
		s0 := window[0][pl.Rows[0]]
		s1 := window[1][pl.Rows[1]]
		s2 := window[2][pl.Rows[2]]
		mult, code, isJackpot := m.LineMultiplier(s0, s1, s2, pl.Line)
		if mult > 0 {
			payout := mult * stakePerLine
			res.LineWins = append(res.LineWins, LineWin{
				Line:       pl.Line,
				Name:       pl.Name,
				Symbols:    [3]int{s0, s1, s2},
				ComboCode:  code,
				Multiplier: mult,
				Payout:     payout,
				IsJackpot:  isJackpot,
			})
			res.TotalMultiplier += mult
			res.TotalPayout += payout
			if isJackpot {
				res.Jackpot = true
			}
		}
	}
	return res, nil
}

// Spin executes one server-authoritative Shenmue Slot House spin using the exact
// 66-entry weighted stop tables at DSLT/MAPINFO.BIN 0x380dc..0x3858c.
func (m *Machine) Spin(
	level int,
	linesPlayed int,
	stakePerLine int,
	draw func(int) (int, error),
) (SpinResult, error) {
	if level < 0 || level >= len(m.manifest.Levels) {
		return SpinResult{}, fmt.Errorf("invalid slot level %d", level)
	}
	if draw == nil {
		return SpinResult{}, errors.New("missing slot draw source")
	}
	tbl := m.manifest.Levels[level]
	var stops [3]int
	for reel := 0; reel < 3; reel++ {
		r, err := draw(66)
		if err != nil {
			return SpinResult{}, err
		}
		if r < 0 || r >= 66 {
			return SpinResult{}, fmt.Errorf("invalid slot reel roll %d", r)
		}
		stops[reel] = tbl.ReelStops[reel][r]
	}
	res, err := m.EvaluateStops(level, stops, linesPlayed, stakePerLine)
	if err != nil {
		return SpinResult{}, err
	}
	if res.Jackpot && len(m.manifest.JackpotPrizes) > 0 {
		idx, err := draw(len(m.manifest.JackpotPrizes))
		if err != nil {
			return SpinResult{}, err
		}
		if idx < 0 || idx >= len(m.manifest.JackpotPrizes) {
			return SpinResult{}, fmt.Errorf("invalid jackpot prize index %d", idx)
		}
		p := m.manifest.JackpotPrizes[idx]
		res.JackpotPrize = &p
	}
	return res, nil
}

// TheoreticalRTP computes the exact analytical Return-To-Player ratio for a
// given machine level (0..5) and linesPlayed (1..5) over all 66^3 outcomes.
func (m *Machine) TheoreticalRTP(level, linesPlayed int) (float64, error) {
	if level < 0 || level >= len(m.manifest.Levels) {
		return 0, fmt.Errorf("invalid slot level %d", level)
	}
	if linesPlayed < 1 || linesPlayed > m.manifest.MaxLines {
		return 0, fmt.Errorf("invalid lines played %d", linesPlayed)
	}
	tbl := m.manifest.Levels[level]
	counts := [3]map[int]int{{}, {}, {}}
	for reel := 0; reel < 3; reel++ {
		for _, stop := range tbl.ReelStops[reel] {
			counts[reel][stop]++
		}
	}
	totalWeight := float64(66 * 66 * 66)
	var totalWin float64
	for p0, w0 := range counts[0] {
		for p1, w1 := range counts[1] {
			for p2, w2 := range counts[2] {
				w := float64(w0 * w1 * w2)
				var spinMult int
				for i := 0; i < linesPlayed; i++ {
					pl := m.manifest.Paylines[i]
					s0 := m.manifest.ReelStrips[0][p0+pl.Rows[0]]
					s1 := m.manifest.ReelStrips[1][p1+pl.Rows[1]]
					s2 := m.manifest.ReelStrips[2][p2+pl.Rows[2]]
					mult, _, _ := m.LineMultiplier(s0, s1, s2, pl.Line)
					spinMult += mult
				}
				totalWin += w * float64(spinMult)
			}
		}
	}
	return totalWin / (totalWeight * float64(linesPlayed)), nil
}
